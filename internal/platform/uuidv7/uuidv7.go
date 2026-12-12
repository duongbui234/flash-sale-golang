// Package uuidv7 port v7() của package uuid 14.0.0 (dist-node/v7.js) mà
// ProductService dùng cho id sản phẩm (product.service.ts:66; SP3 lát 3e):
// trạng thái đơn điệu toàn tiến trình (msecs, seq), seq khởi từ byte ngẫu
// nhiên khi sang mili giây mới, tăng 1 (tràn 32 bit ⇒ msecs+1) khi đồng hồ
// không tiến. Không dùng github.com/google/uuid NewV7: cách đếm khác.
package uuidv7

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// Sinh giữ _state của v7.js. Dùng chung một Sinh cho cả tiến trình (như
// module ESM của Nest).
type Sinh struct {
	mu    sync.Mutex
	now   func() time.Time
	rng   func(b *[16]byte)
	msecs float64 // -Inf lúc đầu
	coMoc bool
	seq   int32
}

// Moi dựng Sinh. now nil ⇒ time.Now; rng nil ⇒ crypto/rand (rng() của uuid:
// crypto.getRandomValues 16 byte).
func Moi(now func() time.Time, rng func(b *[16]byte)) *Sinh {
	if now == nil {
		now = clock.NowUTC
	}
	if rng == nil {
		rng = func(b *[16]byte) { _, _ = rand.Read(b[:]) }
	}
	return &Sinh{now: now, rng: rng}
}

// Moi1 = v7() không tuỳ chọn: Date.now(), rồi rng(), rồi updateV7State và
// v7Bytes.
func (s *Sinh) Moi1() uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := float64(s.now().UnixMilli())
	var r [16]byte
	s.rng(&r)
	if !s.coMoc || now > s.msecs {
		s.seq = int32(uint32(r[6])<<23 | uint32(r[7])<<16 | uint32(r[8])<<8 | uint32(r[9]))
		s.msecs, s.coMoc = now, true
	} else {
		s.seq++ // (seq + 1) | 0: tràn int32 quấn như Go
		if s.seq == 0 {
			s.msecs++
		}
	}
	return byteV7(r, s.msecs, uint32(s.seq))
}

// byteV7 = v7Bytes(rnds, msecs, seq). msecs là số JS (≤ 2^53): các phép
// `(msecs / 2^k) & 0xff` lấy ToInt32 của thương — với msecs ≥ 0 và < 2^48
// đúng bằng byte của số nguyên.
func byteV7(r [16]byte, msecs float64, seq uint32) uuid.UUID {
	m := uint64(msecs)
	var b uuid.UUID
	b[0] = byte(m >> 40)
	b[1] = byte(m >> 32)
	b[2] = byte(m >> 24)
	b[3] = byte(m >> 16)
	b[4] = byte(m >> 8)
	b[5] = byte(m)
	b[6] = 0x70 | byte(seq>>28&0x0f)
	b[7] = byte(seq >> 20)
	b[8] = 0x80 | byte(seq>>14&0x3f)
	b[9] = byte(seq >> 6)
	b[10] = byte(seq<<2) | r[10]&0x03
	copy(b[11:], r[11:16])
	return b
}
