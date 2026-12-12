// Sinh corpus đối chiếu sanitize-html (Node, đúng bản Nest dùng) cho port Go
// internal/platform/sanitize. Chạy trong thư mục backend của repo Nest:
//   node scripts/sanitize/sinh-corpus.mjs <thư-mục-backend-nest> <số-ca-ngẫu-nhiên> <seed> > out.jsonl
// Mỗi dòng: {"in": "...", "plain": "...", "rich": "..."}.
import { createRequire } from 'node:module';
import path from 'node:path';

const [backend = '.', soCaArg = '2000', seedArg = '1'] = process.argv.slice(2);
const req = createRequire(path.resolve(backend, 'package.json'));
const sanitizeHtml = req('sanitize-html');

const PLAIN = { allowedTags: [], allowedAttributes: {} };
const RICH = {
    allowedTags: ['b', 'i', 'em', 'strong', 'a', 'p', 'br', 'ul', 'ol', 'li', 'h2', 'h3', 'blockquote', 'code'],
    allowedAttributes: { a: ['href', 'title', 'rel', 'target'] },
    allowedSchemes: ['http', 'https', 'mailto'],
    allowedSchemesAppliedToAttributes: ['href'],
    transformTags: {
        a: (tagName, attribs) => ({ tagName: 'a', attribs: { ...attribs, rel: 'noopener noreferrer', target: '_blank' } }),
    },
    disallowedTagsMode: 'discard',
};
const plain = (s) => sanitizeHtml(s, PLAIN).trim();
const rich = (s) => sanitizeHtml(s, RICH).trim();

// Ca viết tay: dữ liệu thật hay gặp + các ngóc ngách đã biết của htmlparser2.
const tay = [
    '', '   ', 'Shop Điện Máy Xanh', '  Tên có khoảng trắng  ', 'Tom & Jerry', 'a < b > c', '"quoted" \'single\'',
    '<b>đậm</b> thường', '<script>alert(1)</script>Xin chào', '<style>p{}</style>x', '<p>Mô tả <a href="https://x.vn">link</a></p>',
    '<a href="javascript:alert(1)">x</a>', '<a href="  java\tscript:alert(1)">x</a>', '<a href="//evil.com">x</a>',
    '<a href="mailto:a@b.c" title="t" onclick="x()">m</a>', '<a href="/rel" rel="nofollow" target="_self">r</a>',
    '<a href="">e</a>', '<a title="">e</a>', '<a href=x&amp;y>q</a>', '<a href="?a=1&b=2&copy=3">q</a>',
    '&amp; &lt; &gt; &quot; &#39; &#x27; &nbsp; &copy &notit; &notin; &AMP &Afr; &NotEqualTilde;',
    '&#0; &#128; &#xD800; &#x110000; &#99999999999999999999; &# &#x; &#65', '&', '&am', '&amp', 'x &notin y',
    '<p>a<p>b', '<li>1<li>2', '<ul><li>a</ul>', '</p>', '</br>', '<br>', '<br/>', '<BR >', '<B>Hoa</B>',
    '<!-- comment -->sau', '<!-->x', '<![CDATA[x]]>y', '<!DOCTYPE html>z', '<?xml x?>w', '</ x>', '</>',
    '<textarea><b>x</b></textarea>t', '<title>a &amp; b</title>', '<xmp><b></xmp>', '<option>o<b>x</option>sau',
    '<svg><p/>x</svg>y', '<math><mi/><p/>z</math>', '<div>khối</div>', '<h1>H1</h1><h2>H2</h2>', '<img src=x onerror=alert(1)>',
    '<scr<script>ipt>alert(1)</script>', '<a <b>c</b>', '<a href="x', 'abc <b', 'abc <', ' x ', '﻿x﻿',
    '\u0085x\u0085', 'x ', 'İ<İ>x</İ>', '<a href="http://x" href="javascript:y">d</a>', '<a HREF="http://X">D</a>',
    '<a href="&#106;avascript:alert(1)">x</a>', '<a href="java&#x0A;script:x">x</a>', '<a href="h<!--x-->ttp:y">z</a>',
    '😀 emoji &#x1F600;', 'Giá 100.000đ & giảm 50%!', '<blockquote>q</blockquote><code>c</code>', '<p><strong>s</strong><em>e</em></p>',
];

let seed = Number(seedArg) >>> 0 || 1;
const rnd = () => { seed ^= seed << 13; seed >>>= 0; seed ^= seed >>> 17; seed ^= seed << 5; seed >>>= 0; return seed / 4294967296; };
const pick = (xs) => xs[Math.floor(rnd() * xs.length)];
const TOK = [
    '<', '>', '</', '/', '/>', '=', '"', "'", '&', '#', 'x', ';', ' ', '\n', '\t', '\r', '\f',
    'a', 'b', 'p', 'i', 'br', 'li', 'ul', 'ol', 'h2', 'h1', 'h3', 'em', 'strong', 'code', 'blockquote', 'div', 'span', 'img',
    'script', 'style', 'title', 'textarea', 'option', 'xmp', 'svg', 'math', 'mi', 'tr', 'td', 'select', 'input', 'html', 'body',
    'href', 'title', 'rel', 'target', 'onclick', 'src', 'HREF', 'A', 'B', 'P', 'Script',
    'javascript:', 'JaVaScRiPt:', 'http://x.vn', 'https:', 'mailto:', 'data:', '//', '\\\\', 'vbscript:', ':',
    '<!--', '-->', '<![CDATA[', ']]>', '<!', '<?', '?>', '--', '[', ']',
    'amp', 'lt', 'gt', 'quot', 'not', 'notin', 'copy', 'nbsp', 'AMP', 'Afr', 'NotEqualTilde', 'AElig', 'aelig', 'zwj',
    '&amp;', '&lt;', '&#', '&#x', '&#0;', '&#128;', '&#x1F600;', '&#xD800', '&#9999999999', '0', '9', 'f', 'F', 'Z', '1',
    'é', 'Đ', 'ạ', '😀', 'İ', ' ', '﻿', '\u0085', ' ', '　', 'Shop ', 'giá ', '100%', '\0', '\x01', '\x7f',
];
const ngau = () => {
    const n = 1 + Math.floor(rnd() * 24);
    let s = '';
    for (let i = 0; i < n; i++) s += pick(TOK);
    return s;
};

const soCa = Number(soCaArg);
const all = [...tay];
for (let i = 0; i < soCa; i++) all.push(ngau());
const seen = new Set();
for (const s of all) {
    if (seen.has(s)) continue;
    seen.add(s);
    process.stdout.write(JSON.stringify({ in: s, plain: plain(s), rich: rich(s) }) + '\n');
}
