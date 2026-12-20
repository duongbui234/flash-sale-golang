// internal/platform/storage/s3.go
//
// Client S3 tối thiểu cho MinioService (SP3 lát 3d.2): đúng bốn lời gọi
// core/storage/minio.service.ts dùng — presignedPutObject, presignedPostPolicy,
// statObject, removeObject — cộng lời hỏi ?location mà minio-js 8.0.7 làm trước
// chúng khi client không khai region. Ký AWS SigV4 bằng thư viện chuẩn (không
// thêm minio-go vào go.mod: thêm dependency cần chủ dự án đồng ý — phiếu
// docs/superpowers/specs/2026-12-12-sp3d-anh-upload.md, quyết định 3d.2 ý 1).
//
// Byte của URL ký PUT và form POST khớp minio-js (signing.js presignSignatureV4,
// postPresignSignatureV4; client.js getRequestOptions, presignedPostPolicy;
// helper.js uriEscape, makeDateLong) — corpus testdata/ky.jsonl
// (scripts/probe/p-s3ky.mjs) khoá từng byte. Chỉ kiểu path-style (MinIO):
// endpoint Amazon (s3.amazonaws.com…) bị từ chối khi dựng.
package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

const (
	thuatToanV4    = "AWS4-HMAC-SHA256"
	regionMacDinh  = "us-east-1" // helpers.DEFAULT_REGION
	payloadKhongKy = "UNSIGNED-PAYLOAD"
	hashRong       = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" // sha256("")
)

// Lỗi tương ứng lớp lỗi của minio-js. Nest không map lớp nào ⇒ 500.
var (
	ErrTenObject   = errors.New("storage: tên object không hợp lệ (InvalidObjectNameError)")
	ErrAnDanh      = errors.New("storage: thiếu access/secret key (AnonymousRequestError)")
	ErrKhongTimObj = errors.New("storage: object không tồn tại (NotFound)")
)

// CauHinhS3 là tham số new Minio.Client({...}) của MinioService.
type CauHinhS3 struct {
	Endpoint  string // MINIO_ENDPOINT
	Port      int    // MINIO_PORT; 0 ⇒ 80/443 như minio-js
	SSL       bool   // MINIO_USE_SSL
	AccessKey string
	SecretKey string
	// Region: "" ⇒ hỏi GET /<bucket>?location rồi nhớ theo bucket (Nest không
	// khai region). Corpus chữ ký đặt sẵn để không đi mạng.
	Region string
}

// S3 là client; dùng chung giữa các goroutine.
type S3 struct {
	host   string // endPoint.toLowerCase()
	port   int
	ssl    bool
	access string
	secret string
	region string
	http   *http.Client

	mu      sync.Mutex
	regions map[string]string // regionMap của minio-js

	tre func() time.Duration // chờ trước lần thử lại (treThuLai); test tráo
}

// MoiS3 dựng client. hc nil ⇒ http.Client có timeout 30 s.
func MoiS3(c CauHinhS3, hc *http.Client) (*S3, error) {
	h := strings.ToLower(c.Endpoint)
	if h == "" {
		return nil, errors.New("storage: thiếu MINIO_ENDPOINT")
	}
	if h == "s3.amazonaws.com" || h == "s3.cn-north-1.amazonaws.com.cn" {
		return nil, errors.New("storage: endpoint Amazon (virtual-host) chưa hỗ trợ")
	}
	p := c.Port
	if p == 0 {
		p = 80
		if c.SSL {
			p = 443
		}
	}
	if p < 0 || p > 65535 {
		return nil, fmt.Errorf("storage: MINIO_PORT %d không hợp lệ", c.Port)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &S3{host: h, port: p, ssl: c.SSL, access: c.AccessKey, secret: c.SecretKey, region: c.Region,
		http: hc, regions: map[string]string{}, tre: treThuLai}, nil
}

// maThuLai: retryHttpCodes của minio-js 8.0.7 (internal/request.js).
var maThuLai = map[int]bool{408: true, 429: true, 499: true, 500: true, 502: true, 503: true, 504: true, 520: true}

// treThuLai: getExpBackOffDelay(1, 100, 60000) của requestWithRetry —
// 100·2¹ + ngẫu nhiên [0, 200) ms.
func treThuLai() time.Duration {
	const b = 200 * time.Millisecond
	return b + time.Duration(rand.Int64N(int64(b)))
}

// LoiHetThuLai: requestWithRetry hết lượt — `new Error('Request failed after
// 1 retries: Error: Retryable HTTP status: <mã>')`, không qua
// parseResponseError (không thân, không quên region).
type LoiHetThuLai struct{ Status int }

func (e *LoiHetThuLai) Error() string {
	return fmt.Sprintf("Request failed after 1 retries: Error: Retryable HTTP status: %d", e.Status)
}

// guiThuLai là requestWithRetry với MAX_RETRIES 1 (MinioService không khai
// retryOptions): mã trong maThuLai ⇒ chờ s.tre() rồi gửi lại ĐÚNG request đã
// ký (minio-js dùng lại reqOptions: cùng x-amz-date, cùng chữ ký); lần hai vẫn
// mã thử lại ⇒ *LoiHetThuLai. Lỗi mạng trả ngay, không thử lại.
func (s *S3) guiThuLai(ctx context.Context, req *http.Request) (*http.Response, error) {
	for lan := 0; ; lan++ {
		res, err := s.http.Do(req.Clone(ctx))
		if err != nil || !maThuLai[res.StatusCode] {
			return res, err
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if lan >= 1 {
			return nil, &LoiHetThuLai{Status: res.StatusCode}
		}
		t := time.NewTimer(s.tre())
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		}
	}
}

func (s *S3) giaoThuc() string {
	if s.ssl {
		return "https:"
	}
	return "http:"
}

func (s *S3) anDanh() bool { return s.access == "" || s.secret == "" }

// hostHeader: headers.host của getRequestOptions — kèm cổng khi khác cổng
// mặc định của giao thức; host có ':' (IPv6) thì bọc [] (joinHostPort).
func (s *S3) hostHeader() string {
	if (!s.ssl && s.port != 80) || (s.ssl && s.port != 443) {
		if strings.Contains(s.host, ":") {
			return "[" + s.host + "]:" + strconv.Itoa(s.port)
		}
		return s.host + ":" + strconv.Itoa(s.port)
	}
	return s.host
}

// tenObjectHopLe: isValidObjectName — 1 ≤ length ≤ 1024 (đơn vị UTF-16).
func tenObjectHopLe(key string) bool {
	n := len(utf16.Encode([]rune(key)))
	return n > 0 && n <= 1024
}

// uriEscape: encodeURIComponent rồi %-hoá thêm !'()* (helper.js:94). Chuỗi là
// UTF-8 hợp lệ (đọc từ DB) nên không có nhánh URIError của surrogate lẻ.
func uriEscape(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0xF])
	}
	return b.String()
}

func uriResourceEscape(s string) string { return strings.ReplaceAll(uriEscape(s), "%2F", "/") }

func ngayDai(t time.Time) string  { return t.UTC().Format("20060102T150405Z") }
func ngayNgan(t time.Time) string { return t.UTC().Format("20060102") }
func scope(region string, t time.Time) string {
	return ngayNgan(t) + "/" + region + "/s3/aws4_request"
}

func hmacSHA256(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

func (s *S3) khoaKy(t time.Time, region string) []byte {
	k := hmacSHA256([]byte("AWS4"+s.secret), ngayNgan(t))
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, "s3")
	return hmacSHA256(k, "aws4_request")
}

// canonical: getCanonicalRequest (signing.js). headers đã viết thường; giá trị
// gộp dãy dấu cách liên tiếp thành một.
func canonical(method, duong string, headers map[string]string, signed []string, payload string) string {
	res, q, _ := strings.Cut(duong, "?")
	if q != "" {
		ps := strings.Split(q, "&")
		sort.Strings(ps)
		for i, p := range ps {
			if !strings.Contains(p, "=") {
				ps[i] = p + "="
			}
		}
		q = strings.Join(ps, "&")
	}
	var h strings.Builder
	for _, k := range signed {
		h.WriteString(k + ":" + gopDauCach(headers[k]) + "\n")
	}
	return strings.Join([]string{strings.ToUpper(method), res, q, h.String(), strings.Join(signed, ";"), payload}, "\n")
}

func gopDauCach(v string) string {
	for strings.Contains(v, "  ") {
		v = strings.ReplaceAll(v, "  ", " ")
	}
	return v
}

func (s *S3) chuoiKy(can string, t time.Time, region string) string {
	h := sha256.Sum256([]byte(can))
	return thuatToanV4 + "\n" + ngayDai(t) + "\n" + scope(region, t) + "\n" + hex.EncodeToString(h[:])
}

// KyPUT là presignedPutObject(bucket, key, expires) ở thời điểm luc.
func (s *S3) KyPUT(ctx context.Context, bucket, key string, expires int, luc time.Time) (string, error) {
	if !tenObjectHopLe(key) {
		return "", ErrTenObject
	}
	if s.anDanh() {
		return "", ErrAnDanh
	}
	region, err := s.Region(ctx, bucket)
	if err != nil {
		return "", err
	}
	host := s.hostHeader()
	cred := s.access + "/" + scope(region, luc)
	q := "X-Amz-Algorithm=" + thuatToanV4 +
		"&X-Amz-Credential=" + uriEscape(cred) +
		"&X-Amz-Date=" + ngayDai(luc) +
		"&X-Amz-Expires=" + strconv.Itoa(expires) +
		"&X-Amz-SignedHeaders=host"
	duong := "/" + bucket + "/" + uriResourceEscape(key) + "?" + q
	can := canonical(http.MethodPut, duong, map[string]string{"host": host}, []string{"host"}, payloadKhongKy)
	sig := hex.EncodeToString(hmacSHA256(s.khoaKy(luc, region), s.chuoiKy(can, luc, region)))
	return s.giaoThuc() + "//" + host + duong + "&X-Amz-Signature=" + sig, nil
}

// FormPost là { postURL, formData } của presignedPostPolicy; FormData giữ thứ
// tự gán key của PostPolicy (bucket, key, Content-Type, x-amz-date,
// x-amz-algorithm, x-amz-credential, policy, x-amz-signature).
type FormPost struct {
	URL      string
	FormData FormData
}

// FormData là object JS có thứ tự key.
type FormData [][2]string

// Lay trả giá trị của key (hay "").
func (f FormData) Lay(k string) string {
	for _, kv := range f {
		if kv[0] == k {
			return kv[1]
		}
	}
	return ""
}

func (f FormData) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range f {
		if i > 0 {
			b.WriteByte(',')
		}
		for j, s := range kv {
			v, err := json.Marshal(s)
			if err != nil {
				return nil, err
			}
			b.Write(v)
			if j == 0 {
				b.WriteByte(':')
			}
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// chuoiJSON: JSON.stringify của chuỗi UTF-8 hợp lệ — chỉ escape " \ và byte
// điều khiển; KHÔNG escape <, >, & hay U+2028/2029 như json.Marshal.
func chuoiJSON(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\f':
			b.WriteString(`\f`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xF])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
}

// isoJS: Date.prototype.toISOString (năm 0000–9999).
func isoJS(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// KyPOST là chuỗi lệnh của generatePresignedPostPolicy: setBucket, setKey,
// setExpires(het), setContentLengthRange(min, max), setContentType(mime) rồi
// presignedPostPolicy ở thời điểm luc.
func (s *S3) KyPOST(ctx context.Context, bucket, key string, het time.Time, min, max int64, mime string, luc time.Time) (*FormPost, error) {
	if !tenObjectHopLe(key) {
		return nil, ErrTenObject
	}
	if mime == "" {
		return nil, errors.New("storage: content-type cannot be null")
	}
	if s.anDanh() {
		return nil, ErrAnDanh
	}
	region, err := s.Region(ctx, bucket)
	if err != nil {
		return nil, err
	}
	ngay := ngayDai(luc)
	cred := s.access + "/" + scope(region, luc)
	var p bytes.Buffer
	p.WriteString(`{"conditions":[["eq","$bucket",`)
	chuoiJSON(&p, bucket)
	p.WriteString(`],["eq","$key",`)
	chuoiJSON(&p, key)
	p.WriteString(`],["content-length-range",` + strconv.FormatInt(min, 10) + "," + strconv.FormatInt(max, 10) + `],["eq","$Content-Type",`)
	chuoiJSON(&p, mime)
	p.WriteString(`],["eq","$x-amz-date",`)
	chuoiJSON(&p, ngay)
	p.WriteString(`],["eq","$x-amz-algorithm","` + thuatToanV4 + `"],["eq","$x-amz-credential",`)
	chuoiJSON(&p, cred)
	p.WriteString(`]],"expiration":"` + isoJS(het) + `"}`)
	pol := base64.StdEncoding.EncodeToString(p.Bytes())
	sig := hex.EncodeToString(hmacSHA256(s.khoaKy(luc, region), pol))
	cong := ""
	if s.port != 80 && s.port != 443 {
		cong = ":" + strconv.Itoa(s.port)
	}
	return &FormPost{
		URL: s.giaoThuc() + "//" + s.host + cong + "/" + bucket,
		FormData: FormData{
			{"bucket", bucket}, {"key", key}, {"Content-Type", mime},
			{"x-amz-date", ngay}, {"x-amz-algorithm", thuatToanV4}, {"x-amz-credential", cred},
			{"policy", pol}, {"x-amz-signature", sig},
		},
	}, nil
}

// ThongTin là phần statObject mà MinioService đọc.
type ThongTin struct {
	Size        int64
	ContentType string // metaData['content-type']; "" khi S3 không trả
}

// Stat là statObject (HEAD). 404 ⇒ ErrKhongTimObj; lỗi khác giữ nguyên.
func (s *S3) Stat(ctx context.Context, bucket, key string) (ThongTin, error) {
	if !tenObjectHopLe(key) {
		return ThongTin{}, ErrTenObject
	}
	res, err := s.goi(ctx, http.MethodHead, bucket, key, "", "", 200)
	if err != nil {
		return ThongTin{}, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	n, err := strconv.ParseInt(res.Header.Get("Content-Length"), 10, 64)
	if err != nil {
		return ThongTin{}, fmt.Errorf("storage: content-length lạ: %w", err)
	}
	return ThongTin{Size: n, ContentType: res.Header.Get("Content-Type")}, nil
}

// Xoa là removeObject (DELETE; 200 hay 204).
func (s *S3) Xoa(ctx context.Context, bucket, key string) error {
	if !tenObjectHopLe(key) {
		return ErrTenObject
	}
	res, err := s.goi(ctx, http.MethodDelete, bucket, key, "", "", 200, 204)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return nil
}

// LoiS3 là thân lỗi XML của S3 (parseResponseError).
type LoiS3 struct {
	Status int
	Code   string `xml:"Code"`
	Region string `xml:"Region"`
	Msg    string `xml:"Message"`

	// coThan: phản hồi có thân (minio-js khi đó dựng lỗi từ XML — parseError
	// — bỏ message cố định theo mã). maMinio, moTaMinio: header
	// x-minio-error-code, x-minio-error-desc. Chỉ thongDiepJS (gc.go) đọc.
	coThan             bool
	maMinio, moTaMinio string
}

func (e *LoiS3) Error() string { return fmt.Sprintf("storage: S3 %d %s: %s", e.Status, e.Code, e.Msg) }

// Region là getBucketRegionAsync: region cố định, hay đã nhớ, hay hỏi
// ?location (ký bằng us-east-1). AccessDenied không kèm Region ⇒ us-east-1
// (không nhớ); AuthorizationHeaderMalformed có Region ⇒ hỏi lại bằng region đó.
func (s *S3) Region(ctx context.Context, bucket string) (string, error) {
	if s.region != "" {
		return s.region, nil
	}
	s.mu.Lock()
	r, ok := s.regions[bucket]
	s.mu.Unlock()
	if ok {
		return r, nil
	}
	res, err := s.goi(ctx, http.MethodGet, bucket, "", "location", regionMacDinh, 200)
	if err != nil {
		var l *LoiS3
		if !errors.As(err, &l) {
			return "", err
		}
		if l.Code == "AccessDenied" && l.Region == "" {
			return regionMacDinh, nil
		}
		if l.Code != "AuthorizationHeaderMalformed" || l.Region == "" {
			return "", err
		}
		if res, err = s.goi(ctx, http.MethodGet, bucket, "", "location", l.Region, 200); err != nil {
			return "", err
		}
	}
	defer res.Body.Close()
	var lc struct {
		V string `xml:",chardata"`
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	if err := xml.Unmarshal(b, &lc); err != nil {
		return "", fmt.Errorf("storage: XML location: %w", err)
	}
	r = strings.TrimSpace(lc.V)
	if r == "" {
		r = regionMacDinh
	}
	s.mu.Lock()
	s.regions[bucket] = r
	s.mu.Unlock()
	return r, nil
}

// goi ký (header Authorization, SigV4) và gửi một request không thân, thử lại
// một lần như requestWithRetry (guiThuLai). region "" ⇒ Region(bucket). Mã
// trả ngoài ma ⇒ *LoiS3 (HEAD 404 ⇒ ErrKhongTimObj) và quên region đã nhớ của
// bucket như makeRequestStreamAsync.
func (s *S3) goi(ctx context.Context, method, bucket, key, query, region string, ma ...int) (*http.Response, error) {
	if s.anDanh() {
		return nil, ErrAnDanh
	}
	if region == "" {
		var err error
		if region, err = s.Region(ctx, bucket); err != nil {
			return nil, err
		}
	}
	duong := "/" + bucket
	if key != "" {
		duong += "/" + uriResourceEscape(key)
	}
	if query != "" {
		duong += "?" + query
	}
	luc := clock.NowUTC() // giờ thật: MinIO thật từ chối lệch quá 15 phút
	payload := hashRong
	if s.ssl {
		payload = payloadKhongKy
	}
	host := s.hostHeader()
	hd := map[string]string{"host": host, "x-amz-date": ngayDai(luc), "x-amz-content-sha256": payload}
	signed := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	can := canonical(method, duong, hd, signed, payload)
	sig := hex.EncodeToString(hmacSHA256(s.khoaKy(luc, region), s.chuoiKy(can, luc, region)))
	auth := thuatToanV4 + " Credential=" + s.access + "/" + scope(region, luc) +
		", SignedHeaders=" + strings.Join(signed, ";") + ", Signature=" + sig

	req, err := http.NewRequestWithContext(ctx, method, s.giaoThuc()+"//"+host+duong, nil)
	if err != nil {
		return nil, err
	}
	// url.Parse giữ RawPath (dạng %-hoá của duong) vì nó là cách mã hoá hợp
	// lệ của Path: request đi đúng byte đã ký.
	req.Host = host
	req.Header.Set("X-Amz-Date", hd["x-amz-date"])
	req.Header.Set("X-Amz-Content-Sha256", payload)
	req.Header.Set("Authorization", auth)
	req.Header.Set("User-Agent", "flash-sale-golang/storage")
	res, err := s.guiThuLai(ctx, req)
	if err != nil {
		return nil, err
	}
	for _, m := range ma {
		if res.StatusCode == m {
			return res, nil
		}
	}
	defer res.Body.Close()
	s.mu.Lock()
	delete(s.regions, bucket)
	s.mu.Unlock()
	if method == http.MethodHead && res.StatusCode == http.StatusNotFound {
		return nil, ErrKhongTimObj
	}
	l := &LoiS3{Status: res.StatusCode, maMinio: res.Header.Get("X-Minio-Error-Code"),
		moTaMinio: res.Header.Get("X-Minio-Error-Desc")}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	l.coThan = len(b) > 0
	_ = xml.Unmarshal(b, l)
	return nil, l
}
