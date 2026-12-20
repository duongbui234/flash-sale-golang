package replaydiff

// MinIO giả cho replaydiff lát 3d.2 (upload, logo shop). MỘT server dùng
// chung cho N và G: cùng endpoint, cổng ⇒ cùng URL ký trong thân phản hồi.
// Trạng thái object nằm ở bảng zz_s3.objects trong database của BÊN ĐANG
// CHẠY (seed nạp lại mỗi Xoa, dump như mọi bảng); BenS3.Xoa chuyển bảng trước
// khi bên đó chạy (Chay chạy N rồi G tuần tự). Mỗi request phải mang chữ ký
// SigV4 header hợp lệ — kiểm độc lập theo đặc tả AWS, đếm vào SaiKy.
//
// Hỗ trợ: GET /{bucket}?location (LocationConstraint rỗng ⇒ us-east-1),
// HEAD /{bucket}/{key} (200 + Content-Length, Content-Type nếu có; 404),
// DELETE /{bucket}/{key} (204). Dòng có content_type 'x-loi-500' ⇒ HEAD và
// DELETE trả 500 InternalError. Chỉ DELETE (file-gc, spec SP4 §4.9):
// 'x-loi-404-nosuchkey' ⇒ 404 thân XML NoSuchKey có chữ NoSuchKey trong
// Message (nhánh "coi như đã xoá" của deleteBlobAndRow); 'x-loi-404-trong'
// ⇒ 404 không thân (minio-js: message 'Not Found', không khớp mẫu).

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Thông số MinIO giả (cũng là MINIO_* của hai bên).
const (
	S3GiaBucket     = "flashsale"
	S3GiaAccessKey  = "minio-thu"
	S3GiaSecretKey  = "minio-thu-bi-mat"
	s3GiaLoi500     = "x-loi-500"
	s3GiaLoi404Ma   = "x-loi-404-nosuchkey"
	s3GiaLoi404Rong = "x-loi-404-trong"
)

// ThaoTacS3 là một request mức object (có key) đã qua kiểm chữ ký — nhật ký
// so trong replay worker (file-gc, spec SP4 §6.1).
type ThaoTacS3 struct {
	Method string `json:"method"`
	Key    string `json:"key"`
}

// S3Gia là MinIO giả.
type S3Gia struct {
	Srv     *httptest.Server
	SaiKy   atomic.Int64 // số request chữ ký sai
	Goi     atomic.Int64 // số request đã nhận
	mu      sync.Mutex
	pool    *pgxpool.Pool
	loi     []string
	thaoTac []ThaoTacS3
}

// LayThaoTac trả nhật ký thao tác object rồi xoá.
func (s *S3Gia) LayThaoTac() []ThaoTacS3 {
	s.mu.Lock()
	defer s.mu.Unlock()
	ra := s.thaoTac
	s.thaoTac = nil
	return ra
}

// MoS3Gia mở server (nghe 127.0.0.1, cổng ngẫu nhiên).
func MoS3Gia() *S3Gia {
	s := &S3Gia{}
	s.Srv = httptest.NewServer(s)
	return s
}

// Cong là cổng của server.
func (s *S3Gia) Cong() int {
	u, _ := url.Parse(s.Srv.URL)
	p, _ := strconv.Atoi(u.Port())
	return p
}

// DatPool chọn database của bên sắp chạy.
func (s *S3Gia) DatPool(p *pgxpool.Pool) {
	s.mu.Lock()
	s.pool = p
	s.mu.Unlock()
}

// Loi trả các lỗi chữ ký đã gặp (tối đa 20).
func (s *S3Gia) Loi() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.loi)
}

func (s *S3Gia) ghiLoi(m string) {
	s.SaiKy.Add(1)
	s.mu.Lock()
	if len(s.loi) < 20 {
		s.loi = append(s.loi, m)
	}
	s.mu.Unlock()
}

func loiXML(w http.ResponseWriter, code int, ma, msg string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, ma, msg)
}

func (s *S3Gia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Goi.Add(1)
	if err := kiemSigV4(r, S3GiaAccessKey, S3GiaSecretKey); err != nil {
		s.ghiLoi(r.Method + " " + r.RequestURI + ": " + err.Error())
		loiXML(w, http.StatusForbidden, "SignatureDoesNotMatch", err.Error())
		return
	}
	duong := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(duong, "/")
	if bucket != S3GiaBucket {
		loiXML(w, http.StatusNotFound, "NoSuchBucket", "bucket lạ")
		return
	}
	if key == "" {
		if r.Method == http.MethodGet && r.URL.Query().Has("location") {
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>`)
			return
		}
		loiXML(w, http.StatusNotImplemented, "NotImplemented", "S3 giả không hỗ trợ")
		return
	}
	s.mu.Lock()
	pool := s.pool
	s.thaoTac = append(s.thaoTac, ThaoTacS3{Method: r.Method, Key: key})
	s.mu.Unlock()
	if pool == nil {
		loiXML(w, http.StatusInternalServerError, "InternalError", "chưa DatPool")
		return
	}
	ctx := r.Context()
	var size int64
	var ct *string
	err := pool.QueryRow(ctx, `SELECT size, content_type FROM zz_s3.objects WHERE key = $1`, key).Scan(&size, &ct)
	co := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		loiXML(w, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	loi500 := co && ct != nil && *ct == s3GiaLoi500
	switch r.Method {
	case http.MethodHead:
		if loi500 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !co {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		h := w.Header()
		h.Set("Content-Length", strconv.FormatInt(size, 10))
		if ct != nil {
			h.Set("Content-Type", *ct)
		}
		h.Set("ETag", `"d41d8cd98f00b204e9800998ecf8427e"`)
		h.Set("Last-Modified", "Sat, 14 Nov 2026 00:00:00 GMT")
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		if loi500 {
			loiXML(w, http.StatusInternalServerError, "InternalError", "lỗi giả")
			return
		}
		if co && ct != nil && *ct == s3GiaLoi404Ma {
			loiXML(w, http.StatusNotFound, "NoSuchKey", "NoSuchKey: object không có (giả)")
			return
		}
		if co && ct != nil && *ct == s3GiaLoi404Rong {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if _, err := pool.Exec(context.WithoutCancel(ctx), `DELETE FROM zz_s3.objects WHERE key = $1`, key); err != nil {
			loiXML(w, http.StatusInternalServerError, "InternalError", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		loiXML(w, http.StatusNotImplemented, "NotImplemented", "S3 giả không hỗ trợ")
	}
}

// kiemSigV4 kiểm header Authorization AWS4-HMAC-SHA256 theo đặc tả (độc lập
// với cài đặt của storage và minio-js).
func kiemSigV4(r *http.Request, access, secret string) error {
	a := r.Header.Get("Authorization")
	tho, ok := strings.CutPrefix(a, "AWS4-HMAC-SHA256 ")
	if !ok {
		return fmt.Errorf("Authorization lạ %q", a)
	}
	phan := map[string]string{}
	for _, p := range strings.Split(tho, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		phan[k] = v
	}
	cred := strings.Split(phan["Credential"], "/")
	if len(cred) != 5 || cred[0] != access || cred[3] != "s3" || cred[4] != "aws4_request" {
		return fmt.Errorf("Credential lạ %q", phan["Credential"])
	}
	ngay := r.Header.Get("X-Amz-Date")
	if len(ngay) != 16 || ngay[:8] != cred[1] {
		return fmt.Errorf("x-amz-date %q không khớp scope %q", ngay, cred[1])
	}
	payload := r.Header.Get("X-Amz-Content-Sha256")
	if payload != "UNSIGNED-PAYLOAD" && payload != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		return fmt.Errorf("x-amz-content-sha256 lạ %q (thân rỗng)", payload)
	}
	signed := strings.Split(phan["SignedHeaders"], ";")
	if !slices.Contains(signed, "host") || !slices.IsSorted(signed) {
		return fmt.Errorf("SignedHeaders lạ %q", phan["SignedHeaders"])
	}
	duong, query, _ := strings.Cut(r.RequestURI, "?")
	var qs []string
	if query != "" {
		for _, p := range strings.Split(query, "&") {
			if !strings.Contains(p, "=") {
				p += "="
			}
			qs = append(qs, p)
		}
		slices.Sort(qs)
	}
	var can strings.Builder
	can.WriteString(r.Method + "\n" + duong + "\n" + strings.Join(qs, "&") + "\n")
	for _, h := range signed {
		v := r.Header.Get(h)
		if h == "host" {
			v = r.Host
		}
		can.WriteString(h + ":" + strings.Join(strings.Fields(v), " ") + "\n")
	}
	can.WriteString("\n" + strings.Join(signed, ";") + "\n" + payload)
	sum := sha256.Sum256([]byte(can.String()))
	scope := strings.Join(cred[1:], "/")
	chuoi := "AWS4-HMAC-SHA256\n" + ngay + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	mac := func(k []byte, s string) []byte {
		h := hmac.New(sha256.New, k)
		h.Write([]byte(s))
		return h.Sum(nil)
	}
	k := mac([]byte("AWS4"+secret), cred[1])
	k = mac(k, cred[2])
	k = mac(k, "s3")
	k = mac(k, "aws4_request")
	if muon := hex.EncodeToString(mac(k, chuoi)); muon != phan["Signature"] {
		return fmt.Errorf("chữ ký sai (canonical %q)", can.String())
	}
	return nil
}

// BenS3 bọc một bên: trước Xoa chuyển MinIO giả sang database của bên đó và
// chạy DatLai (vd. đặt lại bộ sinh UUID của Go).
type BenS3 struct {
	Ben
	S3     *S3Gia
	Pool   *pgxpool.Pool
	DatLai func()
}

func (b BenS3) Xoa(ctx context.Context) error {
	b.S3.DatPool(b.Pool)
	if b.DatLai != nil {
		b.DatLai()
	}
	return b.Ben.Xoa(ctx)
}
