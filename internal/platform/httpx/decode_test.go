// internal/platform/httpx/decode_test.go
package httpx

import (
	"net/http/httptest"
	"strings"
	"testing"
)

type addItemDTO struct {
	SkuID    string `json:"skuId" validate:"required,uuid4"`
	Quantity int    `json:"quantity" validate:"required,min=1"`
}

func TestDecodeStrict_KeyLa_400_DungThongBaoNestJS(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(
		`{"skuId":"7c9e6679-7425-40de-944b-e07fc1f90ae7","quantity":1,"hacker":"x"}`))
	_, err := DecodeStrict[addItemDTO](r)
	if err == nil {
		t.Fatal("mong đợi lỗi khi có key lạ")
	}
	status, msg := StatusFor(err)
	if status != 400 {
		t.Errorf("status = %d, muốn 400", status)
	}
	// Khớp chuỗi class-validator sinh ra khi forbidNonWhitelisted bật.
	if msg != "property hacker should not exist" {
		t.Errorf("msg = %q, muốn %q", msg, "property hacker should not exist")
	}
}

func TestDecodeStrict_ThieuField_400(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"quantity":1}`))
	_, err := DecodeStrict[addItemDTO](r)
	if err == nil {
		t.Fatal("mong đợi lỗi khi thiếu field required")
	}
	if status, _ := StatusFor(err); status != 400 {
		t.Errorf("status = %d, muốn 400", status)
	}
}

func TestDecodeStrict_HopLe(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(
		`{"skuId":"7c9e6679-7425-40de-944b-e07fc1f90ae7","quantity":2}`))
	dto, err := DecodeStrict[addItemDTO](r)
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if dto.Quantity != 2 {
		t.Errorf("Quantity = %d, muốn 2", dto.Quantity)
	}
}

func TestDecodeStrict_JSONHong_KhongPanic(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{not json`))
	_, err := DecodeStrict[addItemDTO](r)
	if err == nil {
		t.Fatal("mong đợi lỗi khi JSON hỏng")
	}
	if status, _ := StatusFor(err); status != 400 {
		t.Errorf("status = %d, muốn 400", status)
	}
}
