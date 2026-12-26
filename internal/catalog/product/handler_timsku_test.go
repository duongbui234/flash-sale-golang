package product

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type timSkuTreo struct{ han time.Duration }

func (s *timSkuTreo) Tim(ctx context.Context, _ *string, _ int32) ([]SkuTim, error) {
	if h, co := ctx.Deadline(); co {
		s.han = time.Until(h)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// q dài làm ILIKE quét 377.412 SKU quá 20 giây (đo trên dev với 16.000 ký tự). Hết hạn
// thì câu bị huỷ và trả 500, không giữ kết nối của pool tới lúc xong (ID-015).
func TestTimSku_CoHan(t *testing.T) {
	svc := &timSkuTreo{}
	w := httptest.NewRecorder()
	(&handlerTimSku{svc: svc, han: 30 * time.Millisecond}).tim(w, httptest.NewRequest(http.MethodGet, "/api/v1/products/skus/search?q=x", nil))
	if w.Code != http.StatusInternalServerError || svc.han <= 0 || svc.han > 30*time.Millisecond {
		t.Errorf("status %d, hạn %v", w.Code, svc.han)
	}
}
