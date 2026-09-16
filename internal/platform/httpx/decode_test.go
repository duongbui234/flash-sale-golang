// internal/platform/httpx/decode_test.go
package httpx

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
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
	// Khớp chuỗi class-validator sinh ra khi forbidNonWhitelisted bật —
	// ĐỌC TỪ GOLDEN validation-key-la (POST /api/v1/auth/login với key thừa
	// "hacker", chụp từ NestJS thật), không gõ tay.
	want := goldenMsg(t, "validation-key-la")
	if msg != want {
		t.Errorf("msg = %q, muốn %q", msg, want)
	}
}

func TestDecodeStrict_ThieuField_400(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"quantity":1}`))
	_, err := DecodeStrict[addItemDTO](r)
	if err == nil {
		t.Fatal("mong đợi lỗi khi thiếu field required")
	}
	status, msg := StatusFor(err)
	if status != 400 {
		t.Errorf("status = %d, muốn 400", status)
	}
	// Phải là tên property JSON phía client gửi ("skuId"), KHÔNG phải tên
	// field Go ("SkuID") — class-validator báo tên client biết, không phải
	// tên nội bộ struct Go. So khớp toàn bộ chuỗi, không chỉ substring tên
	// field, để không bỏ lọt nếu phần câu chữ xung quanh trôi lệch sau này.
	if msg != "skuId should not be empty" {
		t.Errorf("msg = %q, muốn %q", msg, "skuId should not be empty")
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

// goldenMsg đọc nguyên văn chuỗi `msg` từ một response NestJS ĐÃ CHỤP, thay
// vì gõ lại bằng tay ở đây.
//
// Vì sao: 10 golden trong test/golden/responses/ được chụp XONG rồi không ai
// đọc, trong khi đúng những chuỗi chúng ghim lại được chép tay vào test. Hệ
// quả là chụp lại golden sau một thay đổi bên NestJS KHÔNG làm gì đỏ cả —
// golden mới và hằng số cũ sống song song, và chỉ frontend mới phát hiện ra.
// Đọc từ file khiến golden trở thành bản sao DUY NHẤT của sự thật.
func goldenMsg(t *testing.T, id string) string {
	t.Helper()
	msg, err := golden.Msg(id)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return msg
}
