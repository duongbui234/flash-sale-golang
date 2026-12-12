package sanitize

// Port Tokenizer của htmlparser2@10.1.0 (dist/esm/Tokenizer.js), chế độ HTML,
// decodeEntities = true, một lần write() rồi end() như sanitize-html gọi.
// Chỉ so ký tự ASCII nên làm việc trên byte UTF-8 cho kết quả giống chỉ số
// UTF-16 của JS (byte >= 0x80 không bao giờ khớp ký tự ASCII nào).

type tState int

const (
	sText tState = iota + 1
	sBeforeTagName
	sInTagName
	sInSelfClosingTag
	sBeforeClosingTagName
	sInClosingTagName
	sAfterClosingTagName
	sBeforeAttributeName
	sInAttributeName
	sAfterAttributeName
	sBeforeAttributeValue
	sInAttributeValueDq
	sInAttributeValueSq
	sInAttributeValueNq
	sBeforeDeclaration
	sInDeclaration
	sInProcessingInstruction
	sBeforeComment
	sCDATASequence
	sInSpecialComment
	sInCommentLike
	sBeforeSpecialS
	sBeforeSpecialT
	sSpecialStartSequence
	sInSpecialTag
	sInEntity
)

type quoteType int

const (
	quoteNoValue quoteType = iota
	quoteUnquoted
	quoteSingle
	quoteDouble
)

var (
	seqCdata       = []byte("CDATA[")
	seqCdataEnd    = []byte("]]>")
	seqCommentEnd  = []byte("-->")
	seqScriptEnd   = []byte("</script")
	seqStyleEnd    = []byte("</style")
	seqTitleEnd    = []byte("</title")
	seqTextareaEnd = []byte("</textarea")
	seqXmpEnd      = []byte("</xmp")
)

func isWhitespace(c int) bool {
	return c == ' ' || c == '\n' || c == '\t' || c == '\f' || c == '\r'
}
func isEndOfTagSection(c int) bool { return c == '/' || c == '>' || isWhitespace(c) }
func isASCIIAlpha(c int) bool      { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

type tokenizer struct {
	p              *parser
	state          tState
	buffer         string
	sectionStart   int
	index          int
	entityStart    int
	baseState      tState
	isSpecial      bool
	running        bool
	currentSeq     []byte
	sequenceIndex  int
	entityDecoder  entityDecoder
	pendingEntityS string
}

func newTokenizer(p *parser) *tokenizer {
	t := &tokenizer{p: p, state: sText, baseState: sText, running: true}
	t.entityDecoder = entityDecoder{tree: htmlDecodeTree, emit: t.emitCodePoint}
	return t
}

func sameSeq(a, b []byte) bool { return len(a) > 0 && len(b) > 0 && &a[0] == &b[0] }

func (t *tokenizer) at(i int) int { return charAt(t.buffer, i) }

func (t *tokenizer) write(chunk string) {
	t.buffer = chunk
	t.parse()
}

func (t *tokenizer) end() {
	if t.running {
		t.finish()
	}
}

func (t *tokenizer) stateText(c int) {
	if c == '<' {
		if t.index > t.sectionStart {
			t.p.ontext(t.sectionStart, t.index)
		}
		t.state = sBeforeTagName
		t.sectionStart = t.index
	} else if c == '&' {
		t.startEntity()
	}
}

func (t *tokenizer) stateSpecialStartSequence(c int) {
	isEnd := t.sequenceIndex == len(t.currentSeq)
	var isMatch bool
	if isEnd {
		isMatch = isEndOfTagSection(c)
	} else {
		isMatch = c|0x20 == int(t.currentSeq[t.sequenceIndex])
	}
	if !isMatch {
		t.isSpecial = false
	} else if !isEnd {
		t.sequenceIndex++
		return
	}
	t.sequenceIndex = 0
	t.state = sInTagName
	t.stateInTagName(c)
}

func (t *tokenizer) stateInSpecialTag(c int) {
	if t.sequenceIndex == len(t.currentSeq) {
		if c == '>' || isWhitespace(c) {
			endOfText := t.index - len(t.currentSeq)
			if t.sectionStart < endOfText {
				actual := t.index
				t.index = endOfText
				t.p.ontext(t.sectionStart, endOfText)
				t.index = actual
			}
			t.isSpecial = false
			t.sectionStart = endOfText + 2
			t.stateInClosingTagName(c)
			return
		}
		t.sequenceIndex = 0
	}
	if c|0x20 == int(t.currentSeq[t.sequenceIndex]) {
		t.sequenceIndex++
	} else if t.sequenceIndex == 0 {
		if sameSeq(t.currentSeq, seqTitleEnd) {
			if c == '&' {
				t.startEntity()
			}
		} else if t.fastForwardTo('<') {
			t.sequenceIndex = 1
		}
	} else {
		if c == '<' {
			t.sequenceIndex = 1
		} else {
			t.sequenceIndex = 0
		}
	}
}

func (t *tokenizer) stateCDATASequence(c int) {
	if c == int(seqCdata[t.sequenceIndex]) {
		t.sequenceIndex++
		if t.sequenceIndex == len(seqCdata) {
			t.state = sInCommentLike
			t.currentSeq = seqCdataEnd
			t.sequenceIndex = 0
			t.sectionStart = t.index + 1
		}
	} else {
		t.sequenceIndex = 0
		t.state = sInDeclaration
		t.stateInDeclaration(c)
	}
}

func (t *tokenizer) fastForwardTo(c int) bool {
	for {
		t.index++
		if t.index >= len(t.buffer) {
			break
		}
		if int(t.buffer[t.index]) == c {
			return true
		}
	}
	t.index = len(t.buffer) - 1
	return false
}

func (t *tokenizer) stateInCommentLike(c int) {
	if c == int(t.currentSeq[t.sequenceIndex]) {
		t.sequenceIndex++
		if t.sequenceIndex == len(t.currentSeq) {
			if sameSeq(t.currentSeq, seqCdataEnd) {
				t.p.oncdata(t.sectionStart, t.index, 2)
			} else {
				t.p.oncomment(t.sectionStart, t.index, 2)
			}
			t.sequenceIndex = 0
			t.sectionStart = t.index + 1
			t.state = sText
		}
	} else if t.sequenceIndex == 0 {
		if t.fastForwardTo(int(t.currentSeq[0])) {
			t.sequenceIndex = 1
		}
	} else if c != int(t.currentSeq[t.sequenceIndex-1]) {
		t.sequenceIndex = 0
	}
}

func (t *tokenizer) startSpecial(seq []byte, offset int) {
	t.isSpecial = true
	t.currentSeq = seq
	t.sequenceIndex = offset
	t.state = sSpecialStartSequence
}

func (t *tokenizer) stateBeforeTagName(c int) {
	switch {
	case c == '!':
		t.state = sBeforeDeclaration
		t.sectionStart = t.index + 1
	case c == '?':
		t.state = sInProcessingInstruction
		t.sectionStart = t.index + 1
	case isASCIIAlpha(c):
		lower := c | 0x20
		t.sectionStart = t.index
		if lower == int(seqScriptEnd[2]) {
			t.state = sBeforeSpecialS
		} else if lower == int(seqTitleEnd[2]) || lower == int(seqXmpEnd[2]) {
			t.state = sBeforeSpecialT
		} else {
			t.state = sInTagName
		}
	case c == '/':
		t.state = sBeforeClosingTagName
	default:
		t.state = sText
		t.stateText(c)
	}
}

func (t *tokenizer) stateInTagName(c int) {
	if isEndOfTagSection(c) {
		t.p.onopentagname(t.sectionStart, t.index)
		t.sectionStart = -1
		t.state = sBeforeAttributeName
		t.stateBeforeAttributeName(c)
	}
}

func (t *tokenizer) stateBeforeClosingTagName(c int) {
	if isWhitespace(c) {
		return
	}
	if c == '>' {
		t.state = sText
		return
	}
	if isASCIIAlpha(c) {
		t.state = sInClosingTagName
	} else {
		t.state = sInSpecialComment
	}
	t.sectionStart = t.index
}

func (t *tokenizer) stateInClosingTagName(c int) {
	if c == '>' || isWhitespace(c) {
		t.p.onclosetag(t.sectionStart, t.index)
		t.sectionStart = -1
		t.state = sAfterClosingTagName
		t.stateAfterClosingTagName(c)
	}
}

func (t *tokenizer) stateAfterClosingTagName(c int) {
	if c == '>' || t.fastForwardTo('>') {
		t.state = sText
		t.sectionStart = t.index + 1
	}
}

func (t *tokenizer) stateBeforeAttributeName(c int) {
	if c == '>' {
		t.p.onopentagend(t.index)
		if t.isSpecial {
			t.state = sInSpecialTag
			t.sequenceIndex = 0
		} else {
			t.state = sText
		}
		t.sectionStart = t.index + 1
	} else if c == '/' {
		t.state = sInSelfClosingTag
	} else if !isWhitespace(c) {
		t.state = sInAttributeName
		t.sectionStart = t.index
	}
}

func (t *tokenizer) stateInSelfClosingTag(c int) {
	if c == '>' {
		t.p.onselfclosingtag(t.index)
		t.state = sText
		t.sectionStart = t.index + 1
		t.isSpecial = false
	} else if !isWhitespace(c) {
		t.state = sBeforeAttributeName
		t.stateBeforeAttributeName(c)
	}
}

func (t *tokenizer) stateInAttributeName(c int) {
	if c == '=' || isEndOfTagSection(c) {
		t.p.onattribname(t.sectionStart, t.index)
		t.sectionStart = t.index
		t.state = sAfterAttributeName
		t.stateAfterAttributeName(c)
	}
}

func (t *tokenizer) stateAfterAttributeName(c int) {
	if c == '=' {
		t.state = sBeforeAttributeValue
	} else if c == '/' || c == '>' {
		t.p.onattribend(quoteNoValue, t.sectionStart)
		t.sectionStart = -1
		t.state = sBeforeAttributeName
		t.stateBeforeAttributeName(c)
	} else if !isWhitespace(c) {
		t.p.onattribend(quoteNoValue, t.sectionStart)
		t.state = sInAttributeName
		t.sectionStart = t.index
	}
}

func (t *tokenizer) stateBeforeAttributeValue(c int) {
	if c == '"' {
		t.state = sInAttributeValueDq
		t.sectionStart = t.index + 1
	} else if c == '\'' {
		t.state = sInAttributeValueSq
		t.sectionStart = t.index + 1
	} else if !isWhitespace(c) {
		t.sectionStart = t.index
		t.state = sInAttributeValueNq
		t.stateInAttributeValueNoQuotes(c)
	}
}

func (t *tokenizer) handleInAttributeValue(c, quote int) {
	if c == quote {
		t.p.onattribdata(t.sectionStart, t.index)
		t.sectionStart = -1
		q := quoteSingle
		if quote == '"' {
			q = quoteDouble
		}
		t.p.onattribend(q, t.index+1)
		t.state = sBeforeAttributeName
	} else if c == '&' {
		t.startEntity()
	}
}

func (t *tokenizer) stateInAttributeValueNoQuotes(c int) {
	if isWhitespace(c) || c == '>' {
		t.p.onattribdata(t.sectionStart, t.index)
		t.sectionStart = -1
		t.p.onattribend(quoteUnquoted, t.index)
		t.state = sBeforeAttributeName
		t.stateBeforeAttributeName(c)
	} else if c == '&' {
		t.startEntity()
	}
}

func (t *tokenizer) stateBeforeDeclaration(c int) {
	if c == '[' {
		t.state = sCDATASequence
		t.sequenceIndex = 0
	} else if c == '-' {
		t.state = sBeforeComment
	} else {
		t.state = sInDeclaration
	}
}

func (t *tokenizer) stateInDeclaration(c int) {
	if c == '>' || t.fastForwardTo('>') {
		t.p.ondeclaration(t.sectionStart, t.index)
		t.state = sText
		t.sectionStart = t.index + 1
	}
}

func (t *tokenizer) stateInProcessingInstruction(c int) {
	if c == '>' || t.fastForwardTo('>') {
		t.p.onprocessinginstruction(t.sectionStart, t.index)
		t.state = sText
		t.sectionStart = t.index + 1
	}
}

func (t *tokenizer) stateBeforeComment(c int) {
	if c == '-' {
		t.state = sInCommentLike
		t.currentSeq = seqCommentEnd
		t.sequenceIndex = 2
		t.sectionStart = t.index + 1
	} else {
		t.state = sInDeclaration
	}
}

func (t *tokenizer) stateInSpecialComment(c int) {
	if c == '>' || t.fastForwardTo('>') {
		t.p.oncomment(t.sectionStart, t.index, 0)
		t.state = sText
		t.sectionStart = t.index + 1
	}
}

func (t *tokenizer) stateBeforeSpecialS(c int) {
	lower := c | 0x20
	if lower == int(seqScriptEnd[3]) {
		t.startSpecial(seqScriptEnd, 4)
	} else if lower == int(seqStyleEnd[3]) {
		t.startSpecial(seqStyleEnd, 4)
	} else {
		t.state = sInTagName
		t.stateInTagName(c)
	}
}

func (t *tokenizer) stateBeforeSpecialT(c int) {
	switch c | 0x20 {
	case int(seqTitleEnd[3]):
		t.startSpecial(seqTitleEnd, 4)
	case int(seqTextareaEnd[3]):
		t.startSpecial(seqTextareaEnd, 4)
	case int(seqXmpEnd[3]):
		t.startSpecial(seqXmpEnd, 4)
	default:
		t.state = sInTagName
		t.stateInTagName(c)
	}
}

func (t *tokenizer) startEntity() {
	t.baseState = t.state
	t.state = sInEntity
	t.entityStart = t.index
	mode := modeAttribute
	if t.baseState == sText || t.baseState == sInSpecialTag {
		mode = modeLegacy
	}
	t.entityDecoder.startEntity(mode)
}

func (t *tokenizer) stateInEntity() {
	n := t.entityDecoder.write(t.buffer, t.index)
	if n >= 0 {
		t.state = t.baseState
		if n == 0 {
			t.index--
		}
		return
	}
	if t.index < len(t.buffer) && t.buffer[t.index] == '&' {
		t.state = t.baseState
		t.index--
		return
	}
	t.index = len(t.buffer) - 1
}

func (t *tokenizer) cleanup() {
	if t.running && t.sectionStart != t.index {
		if t.state == sText || (t.state == sInSpecialTag && t.sequenceIndex == 0) {
			t.p.ontext(t.sectionStart, t.index)
			t.sectionStart = t.index
		} else if t.state == sInAttributeValueDq || t.state == sInAttributeValueSq || t.state == sInAttributeValueNq {
			t.p.onattribdata(t.sectionStart, t.index)
			t.sectionStart = t.index
		}
	}
}

func (t *tokenizer) parse() {
	for t.index < len(t.buffer) && t.running {
		c := int(t.buffer[t.index])
		switch t.state {
		case sText:
			t.stateText(c)
		case sSpecialStartSequence:
			t.stateSpecialStartSequence(c)
		case sInSpecialTag:
			t.stateInSpecialTag(c)
		case sCDATASequence:
			t.stateCDATASequence(c)
		case sInAttributeValueDq:
			t.handleInAttributeValue(c, '"')
		case sInAttributeName:
			t.stateInAttributeName(c)
		case sInCommentLike:
			t.stateInCommentLike(c)
		case sInSpecialComment:
			t.stateInSpecialComment(c)
		case sBeforeAttributeName:
			t.stateBeforeAttributeName(c)
		case sInTagName:
			t.stateInTagName(c)
		case sInClosingTagName:
			t.stateInClosingTagName(c)
		case sBeforeTagName:
			t.stateBeforeTagName(c)
		case sAfterAttributeName:
			t.stateAfterAttributeName(c)
		case sInAttributeValueSq:
			t.handleInAttributeValue(c, '\'')
		case sBeforeAttributeValue:
			t.stateBeforeAttributeValue(c)
		case sBeforeClosingTagName:
			t.stateBeforeClosingTagName(c)
		case sAfterClosingTagName:
			t.stateAfterClosingTagName(c)
		case sBeforeSpecialS:
			t.stateBeforeSpecialS(c)
		case sBeforeSpecialT:
			t.stateBeforeSpecialT(c)
		case sInAttributeValueNq:
			t.stateInAttributeValueNoQuotes(c)
		case sInSelfClosingTag:
			t.stateInSelfClosingTag(c)
		case sInDeclaration:
			t.stateInDeclaration(c)
		case sBeforeDeclaration:
			t.stateBeforeDeclaration(c)
		case sBeforeComment:
			t.stateBeforeComment(c)
		case sInProcessingInstruction:
			t.stateInProcessingInstruction(c)
		case sInEntity:
			t.stateInEntity()
		}
		t.index++
	}
	t.cleanup()
}

func (t *tokenizer) finish() {
	if t.state == sInEntity {
		t.entityDecoder.end()
		t.state = t.baseState
	}
	t.handleTrailingData()
	t.p.onend()
}

func (t *tokenizer) handleTrailingData() {
	endIndex := len(t.buffer)
	if t.sectionStart >= endIndex {
		return
	}
	switch t.state {
	case sInCommentLike:
		if sameSeq(t.currentSeq, seqCdataEnd) {
			t.p.oncdata(t.sectionStart, endIndex, 0)
		} else {
			t.p.oncomment(t.sectionStart, endIndex, 0)
		}
	case sInTagName, sBeforeAttributeName, sBeforeAttributeValue, sAfterAttributeName,
		sInAttributeName, sInAttributeValueSq, sInAttributeValueDq, sInAttributeValueNq,
		sInClosingTagName:
		// Đang dở trong thẻ mở/đóng: bỏ qua (giống htmlparser2).
	default:
		t.p.ontext(t.sectionStart, endIndex)
	}
}

func (t *tokenizer) emitCodePoint(s string, consumed int) {
	if t.baseState != sText && t.baseState != sInSpecialTag {
		if t.sectionStart < t.entityStart {
			t.p.onattribdata(t.sectionStart, t.entityStart)
		}
		t.sectionStart = t.entityStart + consumed
		t.index = t.sectionStart - 1
		t.p.onattribentity(s)
	} else {
		if t.sectionStart < t.entityStart {
			t.p.ontext(t.sectionStart, t.entityStart)
		}
		t.sectionStart = t.entityStart + consumed
		t.index = t.sectionStart - 1
		t.p.ontextentity(s, t.sectionStart)
	}
}
