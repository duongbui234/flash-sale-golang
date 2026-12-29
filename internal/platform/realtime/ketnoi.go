package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// ketNoi là một kết nối WebSocket: Socket của engine.io cộng Client của socket.io.
//
// Hai goroutine: vongDoc (chính goroutine của handler HTTP) và vongGhi. Mọi thứ khác chỉ
// xếp khung vào hàng đợi rồi đi tiếp, nên một client chậm không giữ được ai.
//
// Thứ tự khoá: khongGian.mu trước, ketNoi.mu sau. Không gọi vào khongGian khi đang giữ k.mu.
type ketNoi struct {
	m  *MayChu
	ws *websocket.Conn
	// quyen là header Authorization lúc bắt tay, chỗ lấy token dự phòng.
	quyen string
	// ctx chết là TCP bị cắt ngay, dù thư viện đang làm gì: cả Read, Write và Close đang chờ
	// đều dừng.
	ctx context.Context
	huy context.CancelFunc
	bao chan struct{} // gọi vongGhi dậy
	// demCham: hàng đầy và hết hạn ghi có thể tới cùng lúc, chỉ đếm một lần.
	demCham sync.Once

	mu   sync.Mutex
	hang [][]byte
	dong bool    // vongGhi gửi nốt hàng đợi rồi đóng; không nhận thêm khung nào
	o    []*oCam // theo thứ tự vào, như Map của client.js

	// Nhịp tim của engine.io 4: tới mocPing thì gửi "2" và chờ "3" tới mocPing mới.
	mocPing time.Time
	choPong bool
	giaHan  bool      // lần chờ này đã được gia hạn
	hanVao  time.Time // chưa vào namespace nào thì đóng ở mốc này; zero ⇒ đã từng vào
}

func newKetNoi(m *MayChu, ws *websocket.Conn, tcp net.Conn, quyen string) *ketNoi {
	k := &ketNoi{m: m, ws: ws, quyen: quyen, bao: make(chan struct{}, 1)}
	k.ctx, k.huy = context.WithCancel(context.Background())
	// ws.Close đọc bỏ phần thân còn thiếu của khung dở mà không theo ctx nào, nên client gửi
	// khung dở rồi im sẽ giữ kết nối mãi nếu không tự đóng TCP ở đây.
	context.AfterFunc(k.ctx, func() { _ = tcp.Close() })
	luc := clock.NowMono()
	k.mocPing, k.hanVao = luc.Add(m.nhip.ping), luc.Add(m.nhip.vaoNsp)
	k.hang = [][]byte{m.khungMo(sidNgauNhien())}
	return k
}

// chay phục vụ tới khi kết nối đóng hẳn.
func (k *ketNoi) chay() {
	xong := make(chan struct{})
	go func() {
		defer close(xong)
		k.vongGhi()
	}()
	if k.vongDoc() {
		k.dongEm()
	} else {
		k.huy()
	}
	<-xong
	k.huy()
	_ = k.ws.CloseNow()
	k.mu.Lock()
	ds := k.boHet()
	k.dong = true
	k.mu.Unlock()
	roiHet(ds)
}

// vongDoc trả true khi client sai giao thức (bên gọi đóng êm), false khi kết nối đã đứt.
func (k *ketNoi) vongDoc() bool {
	for {
		loai, b, err := k.ws.Read(k.ctx)
		if err != nil {
			// Quá maxPayload: thư viện đã gửi khung đóng 1009, còn phải đọc bỏ phần dư thì
			// client mới nhận được nó.
			return errors.Is(err, websocket.ErrMessageTooBig)
		}
		if loai != websocket.MessageText || !k.nhan(b) {
			return true
		}
	}
}

// nhan xử lý một khung text. false ⇒ client sai giao thức.
func (k *ketNoi) nhan(b []byte) bool {
	k.mu.Lock()
	if k.dong { // engine.io ở trạng thái closing bỏ mọi gói tới
		k.mu.Unlock()
		return true
	}
	luc := clock.NowMono()
	if len(b) > 0 && b[0] == '3' {
		k.choPong = false
		k.mocPing = luc.Add(k.m.nhip.ping)
	} else if k.choPong && !k.giaHan {
		// Gói khác tới trong lúc chờ pong gia hạn đúng một lần.
		k.giaHan = true
		k.mocPing = luc.Add(k.m.nhip.pong)
	}
	k.mu.Unlock()

	if len(b) == 0 || !utf8.Valid(b) {
		return false
	}
	switch b[0] {
	case '3', '0', '1', '5', '6': // pong đã xét; open, close, upgrade, noop: bỏ qua
		return true
	case '4':
		if len(b) == 1 {
			return false
		}
		g, err := docGoi(b[1:])
		return err == nil && k.xuLy(g)
	}
	return false // gồm "2": ở bản 4 chỉ máy chủ được gửi ping
}

// xuLy là Client.ondecoded. false ⇒ "invalid state", đóng cả kết nối.
func (k *ketNoi) xuLy(g goiVao) bool {
	k.mu.Lock()
	i := slices.IndexFunc(k.o, func(o *oCam) bool { return o.ns.ten == g.nsp })
	var o *oCam
	if i >= 0 {
		o = k.o[i]
	}
	dong := k.dong
	k.mu.Unlock()
	switch {
	case dong:
		return true
	case o == nil && g.loai == goiVaoNsp:
		k.vao(g.nsp, g.duLieu)
	case o == nil, g.loai == goiVaoNsp, g.loai == goiVaoHong:
		return false
	case g.loai == goiRoi:
		k.duoi(o, false)
	case g.loai == goiSuKien:
		o.nhanTin(g.duLieu)
	}
	return true
}

// vao cho client vào một namespace: trả "40" kèm sid riêng TRƯỚC, xác thực sau. Trả "44" là
// frontend không làm mới token, nên chỉ dành cho namespace không có thật.
func (k *ketNoi) vao(nsp string, auth json.RawMessage) {
	ns := k.m.nsp[nsp]
	if ns == nil {
		k.gui(khungGoi(goiVaoHong, nsp, []byte(`{"message":"Invalid namespace"}`)))
		return
	}
	o := &oCam{k: k, ns: ns, song: true}
	o.ctx, o.huy = context.WithCancel(k.ctx)
	k.mu.Lock()
	if k.dong {
		k.mu.Unlock()
		o.huy()
		return
	}
	k.o = append(k.o, o)
	k.hanVao = time.Time{}
	k.xep(khungGoi(goiVaoNsp, nsp, []byte(`{"sid":"`+sidNgauNhien()+`"}`)))
	k.mu.Unlock()
	if ns.kieu != nspTrong {
		go o.vaoCua(tokenSocket(auth, k.quyen))
	}
}

// gui xếp một khung không thuộc namespace nào.
func (k *ketNoi) gui(khung []byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.dong {
		k.xep(khung)
	}
}

// guiCho xếp một khung cho o. Không chặn. o đã rời thì bỏ, nên không sự kiện nào tới client
// sau gói "41" của namespace đó.
func (k *ketNoi) guiCho(o *oCam, khung []byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if o.song && !k.dong {
		k.xep(khung)
	}
}

// xep cần giữ k.mu. Hàng đầy nghĩa là client không đọc kịp: cắt ngay, client tự nối lại.
func (k *ketNoi) xep(khung []byte) {
	if len(k.hang) >= k.m.nhip.hang {
		k.dong = true
		k.hang = nil
		k.demCham.Do(k.m.cham.Inc)
		k.huy()
		return
	}
	k.hang = append(k.hang, khung)
	k.goiDay()
}

func (k *ketNoi) goiDay() {
	select {
	case k.bao <- struct{}{}:
	default:
	}
}

// duoi cho một socket rời namespace của nó, gui41 ⇒ báo client (disconnect(false)).
func (k *ketNoi) duoi(o *oCam, gui41 bool) {
	k.mu.Lock()
	if !o.song || k.dong {
		k.mu.Unlock()
		return
	}
	o.song = false
	k.o = slices.DeleteFunc(k.o, func(x *oCam) bool { return x == o })
	if gui41 {
		k.xep(khungGoi(goiRoi, o.ns.ten, nil))
	}
	k.mu.Unlock()
	roiHet([]*oCam{o})
}

// ngatHet là socket.disconnect(true) của o: "41" cho mọi namespace theo thứ tự vào, rồi đóng
// kết nối. o đã rời ⇒ không làm gì.
func (k *ketNoi) ngatHet(o *oCam) {
	k.mu.Lock()
	if !o.song || k.dong {
		k.mu.Unlock()
		return
	}
	ds := k.boHet()
	for _, x := range ds {
		k.hang = append(k.hang, khungGoi(goiRoi, x.ns.ten, nil))
	}
	k.dong = true
	k.goiDay()
	k.mu.Unlock()
	roiHet(ds)
}

// dongEm gửi nốt hàng đợi rồi đóng bằng khung đóng không mã, không "41". Client thấy
// "transport close" và tự nối lại bằng token đang có.
func (k *ketNoi) dongEm() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.dong {
		k.dong = true
		k.goiDay()
	}
}

// boHet cần giữ k.mu; bên gọi phải roiHet kết quả sau khi nhả khoá.
func (k *ketNoi) boHet() []*oCam {
	ds := k.o
	k.o = nil
	for _, o := range ds {
		o.song = false
	}
	return ds
}

// vongGhi là goroutine duy nhất ghi ra WebSocket.
func (k *ketNoi) vongGhi() {
	defer k.huy()
	hen := time.NewTimer(time.Hour)
	defer hen.Stop()
	for {
		k.mu.Lock()
		if !k.dong {
			k.nhipTim(clock.NowMono())
		}
		lo, dong := k.hang, k.dong
		k.hang = nil
		moc := k.mocPing
		if !k.hanVao.IsZero() && k.hanVao.Before(moc) {
			moc = k.hanVao
		}
		k.mu.Unlock()
		if dong {
			// Hàng còn dài mà client đọc nhỏ giọt thì cũng không chờ quá một hạn ghi.
			defer time.AfterFunc(k.m.nhip.ghi, k.huy).Stop()
		}

		for _, khung := range lo {
			if !k.ghi(khung) {
				return
			}
		}
		if k.ctx.Err() != nil {
			return
		}
		if dong {
			// 1005 là "không mã": khung đóng rỗng như ws.close(). Chờ client đáp tối đa 5 giây.
			_ = k.ws.Close(websocket.StatusNoStatusRcvd, "")
			return
		}
		if len(lo) > 0 {
			continue
		}
		hen.Reset(moc.Sub(clock.NowMono()))
		select {
		case <-k.bao:
		case <-hen.C:
		case <-k.ctx.Done():
			return
		}
	}
}

// ghi gửi một khung, hạn nhip.ghi. false ⇒ kết nối hỏng.
func (k *ketNoi) ghi(khung []byte) bool {
	ctx, huy := context.WithTimeout(k.ctx, k.m.nhip.ghi)
	defer huy()
	err := k.ws.Write(ctx, websocket.MessageText, khung)
	// Hết hạn thì ctx giữ DeadlineExceeded kể cả khi k.ctx bị huỷ ngay sau đó.
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		k.demCham.Do(k.m.cham.Inc)
	}
	return err == nil
}

// nhipTim cần giữ k.mu: gửi ping, hay đóng vì không có pong, hay vì mãi không vào namespace.
func (k *ketNoi) nhipTim(luc time.Time) {
	switch {
	case !k.hanVao.IsZero() && !luc.Before(k.hanVao):
		k.dong = true
	case luc.Before(k.mocPing):
	case k.choPong:
		k.dong = true
	default:
		k.choPong, k.giaHan = true, false
		k.mocPing = luc.Add(k.m.nhip.pong)
		k.hang = append(k.hang, []byte{'2'})
	}
}
