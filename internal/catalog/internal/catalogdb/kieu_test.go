// internal/catalog/internal/catalogdb/kieu_test.go
//
// File viết tay duy nhất trong package sqlc này: `make sqlc` chỉ xoá file có
// dòng đầu là header sqlc, nên file này sống qua mọi lần sinh lại.
//
// ListCategoriesForTree là query ĐẦU TIÊN chạm cột timestamp (spec SP1 §9.3,
// S11) và cột uuid nullable của một context. Test khoá kiểu Go mà override cấp
// gốc của sqlc.yaml phải cho ra: bỏ override timestamp thì CreatedAt thành
// pgtype.Timestamp; viết override nullable dạng chuỗi thì ra con trỏ kép. Test
// đọc kiểu trả về của chính method sinh, nên sqlc đặt tên struct là gì
// (CatalogCategory hay ListCategoriesForTreeRow) cũng không đổi kết luận.
package catalogdb

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestListCategoriesForTree_KieuTheoOverrideGoc(t *testing.T) {
	m := reflect.TypeOf((*Queries).ListCategoriesForTree)
	if m.NumOut() != 2 || m.Out(0).Kind() != reflect.Slice {
		t.Fatalf("ListCategoriesForTree có chữ ký %v, muốn trả ([]<dòng>, error)", m)
	}
	dong := m.Out(0).Elem()

	muon := []struct {
		ten  string
		kieu reflect.Type
	}{
		{"ID", reflect.TypeFor[uuid.UUID]()},
		{"Name", reflect.TypeFor[string]()},
		{"Slug", reflect.TypeFor[string]()},
		{"IconUrl", reflect.TypeFor[*string]()},
		{"Level", reflect.TypeFor[int32]()},
		{"Position", reflect.TypeFor[int32]()},
		{"ParentID", reflect.TypeFor[*uuid.UUID]()},
		{"IsActive", reflect.TypeFor[bool]()},
		{"CreatedAt", reflect.TypeFor[time.Time]()},
		{"UpdatedAt", reflect.TypeFor[time.Time]()},
	}
	if dong.NumField() != len(muon) {
		t.Errorf("%v có %d field, muốn %d (10 cột của catalog.categories)", dong, dong.NumField(), len(muon))
	}
	for i, f := range muon {
		if i >= dong.NumField() {
			break
		}
		got := dong.Field(i)
		if got.Name != f.ten || got.Type != f.kieu {
			t.Errorf("field %d = %s %v, muốn %s %v", i, got.Name, got.Type, f.ten, f.kieu)
		}
	}
}
