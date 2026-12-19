// Package idempotency port IdempotencyService + IdempotencyInterceptor của
// Nest (modules/idempotency/*, SP3 lát 3g) — vòng đời kiểu Stripe cho header
// Idempotency-Key:
//
//  1. Claim (một transaction): INSERT … ON CONFLICT DO NOTHING; trùng ⇒ đọc
//     dòng cũ: hash khác ⇒ 422, COMPLETED ⇒ phát lại response đã lưu,
//     IN_PROGRESS khoá < 30 s ⇒ 409, khoá cũ ⇒ chiếm lại rồi chạy như lần đầu.
//  2. Complete sau handler thành công: COMPLETED + status + body.
//  3. Release khi handler (hay pipe sau interceptor) lỗi: DELETE dòng.
//
// Interceptor của Nest là interceptor cấp method nên chạy SAU guard và TRƯỚC
// pipe (ParseUUIDPipe, ValidationPipe): lỗi validation cũng release. Module
// gọi theo đúng thứ tự đó (xem catalog/review).
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

const (
	khoaCuaSo = 30 * time.Second  // LOCK_WINDOW_MS
	ttl       = 24 * time.Hour    // TTL_MS
	tenHeader = "idempotency-key" // request.headers['idempotency-key']
	daXong    = "COMPLETED"       // platform."IdempotencyStatus"
)

// Lỗi đã chụp (idempotency.interceptor.ts:52, idempotency.service.ts:84,96,113).
// Code (IDEMPOTENCY_*) vào code của thân lỗi Nest 475ac71 (MaLoi).
type loi struct {
	msg string
	s   error
	ma  string
}

func (e loi) Error() string       { return e.msg }
func (e loi) UserMessage() string { return e.msg }
func (e loi) Unwrap() error       { return e.s }
func (e loi) MaLoi() string       { return e.ma }

var (
	ErrThieuKhoa     = loi{`Header "Idempotency-Key" bắt buộc cho endpoint này`, httpx.ErrBadRequest, "IDEMPOTENCY_KEY_MISSING"}
	errKhongNhat     = loi{"Idempotency key state inconsistent — please retry", httpx.ErrConflict, "IDEMPOTENCY_INCONSISTENT"}
	errDungLai       = loi{"Idempotency-Key đã được dùng với request body khác", httpx.ErrUnprocessable, "IDEMPOTENCY_KEY_REUSE"}
	errDangXuLy      = loi{"Request đang được xử lý — vui lòng đợi và retry sau", httpx.ErrConflict, "IDEMPOTENCY_IN_FLIGHT"}
	errKhongThayDong = errors.New("idempotency complete: không thấy dòng (Prisma P2025)")
)

// Deps của Service.
type Deps struct {
	Pool   *pgxpool.Pool
	Han    pg.HanTx
	Logger *slog.Logger
	Now    func() time.Time
}

// Service = IdempotencyService.
type Service struct {
	pool *pgxpool.Pool
	han  pg.HanTx
	log  *slog.Logger
	now  func() time.Time
}

func New(d Deps) *Service {
	s := &Service{pool: d.Pool, han: d.Han, log: d.Logger, now: d.Now}
	if s.now == nil {
		s.now = clock.NowUTC
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

// luc = new Date() của Node: độ phân giải ms.
func (s *Service) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// Phien là một lần chạy qua interceptor cho một request có khoá.
type Phien struct {
	s                    *Service
	khoa, user, diemCuoi string
}

// Replay là response đã lưu: Status cùng data (JSON đã chuẩn hoá như
// JSON.parse/JSON.stringify; nil ⇒ responseBody null).
type Replay struct {
	Status int
	Data   []byte
}

// Bat chạy phần đầu của IdempotencyInterceptor.intercept cho route có
// @UseIdempotency: khoá vắng hay rỗng ⇒ batBuoc ? ErrThieuKhoa : (nil, nil,
// nil) — đi tiếp không dedup. Có khoá ⇒ claim: lần đầu trả Phien (gọi Xong
// hay Nha sau handler); đã xong ⇒ trả Replay.
//
// mauRoute là request.route.path của Express (vd "/api/v1/reviews/:id");
// endpoint = "<METHOD> <mauRoute>".
func (s *Service) Bat(ctx context.Context, r *http.Request, userID, mauRoute string, batBuoc bool) (*Phien, *Replay, error) {
	khoa, _ := httpx.HeaderNode(r, tenHeader)
	if khoa == "" {
		if batBuoc {
			return nil, nil, ErrThieuKhoa
		}
		return nil, nil, nil
	}
	diemCuoi := r.Method + " " + mauRoute
	hash := Hash(jsbody.From(ctx))
	rep, err := s.claim(ctx, khoa, userID, diemCuoi, hash, r.Method)
	if err != nil {
		return nil, nil, err
	}
	if rep != nil {
		return nil, rep, nil
	}
	return &Phien{s: s, khoa: khoa, user: userID, diemCuoi: diemCuoi}, nil, nil
}

func (s *Service) claim(ctx context.Context, khoa, userID, diemCuoi string, hash []byte, method string) (*Replay, error) {
	t, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return nil, err
	}
	defer func() { _ = t.Rollback(ctx) }()
	var rep *Replay
	err = t.Chay(ctx, func(ctx context.Context, c pgx.Tx) error {
		q := platformdb.New(c)
		now := s.luc()
		chen, err := q.ClaimIdempotency(ctx, platformdb.ClaimIdempotencyParams{
			UserID: userID, Endpoint: diemCuoi, Method: method, Key: khoa,
			RequestHash: hash, Now: &now, ExpiresAt: now.Add(ttl),
		})
		if err != nil {
			return fmt.Errorf("idempotency claim: insert: %w", err)
		}
		if len(chen) > 0 {
			return nil
		}
		dong, err := q.GetIdempotency(ctx, platformdb.GetIdempotencyParams{UserID: userID, Endpoint: diemCuoi, Key: khoa})
		if err != nil {
			return fmt.Errorf("idempotency claim: đọc dòng: %w", err)
		}
		if len(dong) == 0 {
			return errKhongNhat
		}
		d := dong[0]
		if !bytes.Equal(d.RequestHash, hash) {
			return errDungLai
		}
		if d.Status == daXong {
			st := 200
			if d.StatusCode != nil {
				st = int(*d.StatusCode)
			}
			rep = &Replay{Status: st}
			if !d.BodyNull {
				b, err := jsjson.Normalize([]byte(d.ResponseBody))
				if err != nil {
					return fmt.Errorf("idempotency claim: response_body: %w", err)
				}
				rep.Data = b
			}
			return nil
		}
		var tuoi time.Duration
		if d.LockedAt != nil {
			tuoi = now.Sub(*d.LockedAt)
		} else {
			tuoi = time.Duration(now.UnixMilli()) * time.Millisecond
		}
		if tuoi < khoaCuaSo {
			return errDangXuLy
		}
		if err := q.TakeoverIdempotency(ctx, platformdb.TakeoverIdempotencyParams{Now: &now, UserID: userID, Endpoint: diemCuoi, Key: khoa}); err != nil {
			return fmt.Errorf("idempotency claim: takeover: %w", err)
		}
		s.log.WarnContext(ctx, "Stale lock takeover", "endpoint", diemCuoi, "lock_age_ms", tuoi.Milliseconds())
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := t.Commit(ctx); err != nil {
		return nil, err
	}
	return rep, nil
}

// Xong = complete(): lưu status + body (JSON của data). Lỗi ⇒ bên gọi trả
// 500 SAU khi Nha (nhánh catch của interceptor bọc cả complete).
func (p *Phien) Xong(ctx context.Context, status int, data []byte) error {
	now := p.s.luc()
	st := int32(status)
	n, err := platformdb.New(p.s.pool).CompleteIdempotency(ctx, platformdb.CompleteIdempotencyParams{
		StatusCode: &st, ResponseBody: string(data), Now: &now,
		UserID: p.user, Endpoint: p.diemCuoi, Key: p.khoa,
	})
	if err != nil {
		return fmt.Errorf("idempotency complete: %w", err)
	}
	if n == 0 {
		return errKhongThayDong
	}
	return nil
}

// Nha = release(): xoá dòng, bỏ qua lỗi.
func (p *Phien) Nha(ctx context.Context) {
	_ = platformdb.New(p.s.pool).ReleaseIdempotency(ctx, platformdb.ReleaseIdempotencyParams{
		UserID: p.user, Endpoint: p.diemCuoi, Key: p.khoa,
	})
}

// Hash = hashRequestBody (canonicalize.util.ts): sha256 của canonicalizeJson;
// body undefined/null ⇒ sha256("").
func Hash(v jsbody.Value) []byte {
	var b []byte
	if k := v.Kieu(); k != jsbody.KieuUndefined && k != jsbody.KieuNull {
		b = chuanHoa(nil, v)
	}
	h := sha256.Sum256(b)
	return h[:]
}

// chuanHoa = canonicalizeJson: object sắp key theo Array.prototype.sort mặc
// định (so đơn vị UTF-16), còn lại JSON.stringify.
func chuanHoa(dst []byte, v jsbody.Value) []byte {
	switch v.Kieu() {
	case jsbody.KieuMang:
		dst = append(dst, '[')
		for i, p := range v.Mang() {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = chuanHoa(dst, p)
		}
		return append(dst, ']')
	case jsbody.KieuObject:
		keys := v.Keys()
		slices.SortStableFunc(keys, soUTF16)
		dst = append(dst, '{')
		for i, k := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = jsjson.AppendChuoi(dst, k)
			dst = append(dst, ':')
			p, _ := v.Lay(k)
			dst = chuanHoa(dst, p)
		}
		return append(dst, '}')
	}
	return append(dst, v.JSON()...)
}

// soUTF16 so hai chuỗi WTF-8 theo dãy đơn vị UTF-16 (thứ tự sort mặc định
// của JS).
func soUTF16(a, b string) int {
	return slices.Compare(donVi(a), donVi(b))
}

// donVi giải WTF-8 (UTF-8 cho phép surrogate lẻ 3 byte) ra đơn vị UTF-16.
func donVi(s string) []uint16 {
	u := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c < 0x80:
			u = append(u, uint16(c))
			i++
		case c < 0xE0 && i+1 < len(s):
			u = append(u, uint16(c&0x1F)<<6|uint16(s[i+1]&0x3F))
			i += 2
		case c < 0xF0 && i+2 < len(s):
			u = append(u, uint16(c&0x0F)<<12|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
		case i+3 < len(s):
			r := rune(c&0x07)<<18 | rune(s[i+1]&0x3F)<<12 | rune(s[i+2]&0x3F)<<6 | rune(s[i+3]&0x3F)
			r -= 0x10000
			u = append(u, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
			i += 4
		default:
			u = append(u, uint16(c))
			i++
		}
	}
	return u
}
