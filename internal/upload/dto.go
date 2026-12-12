// internal/upload/dto.go
//
// DTO của UploadController (modules/upload/dto, oracle e250ac0). Thứ tự check
// = thứ tự BÁO LỖI (decorator viết dưới đứng trước). Corpus testdata/dto.jsonl
// (scripts/probe/p-dto.mjs chạy ValidationPipe THẬT) khoá từng byte msg.
package upload

import (
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

func chuoiKhongRong(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan(ten + " should not be empty"),
		jsquery.IsStringThan(ten + " must be a string"),
	}}
}

var truongSize = jsquery.FieldThan{Name: "size", Checks: []jsquery.CheckThan{
	jsquery.MinThan(1, "size must not be less than 1"),
	jsquery.IsIntThan("size must be an integer number"),
}}

// schemaPresigned là CreatePresignedUrlDto.
var schemaPresigned = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "type", Checks: []jsquery.CheckThan{
		jsquery.IsInSoThan("Loại file không hợp lệ", storage.CacLoai...),
	}},
	chuoiKhongRong("originalName"),
	chuoiKhongRong("mimeType"),
	truongSize,
	chuoiKhongRong("checksum"),
}}

// schemaMedia là ReviewMediaUploadDto (không có type: route tự gắn 8/9).
var schemaMedia = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	chuoiKhongRong("originalName"),
	chuoiKhongRong("mimeType"),
	truongSize,
	chuoiKhongRong("checksum"),
}}

// schemaConfirm là ConfirmUploadDto.
var schemaConfirm = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	chuoiKhongRong("fileObjectId"),
	{Name: "entityType", Checks: []jsquery.CheckThan{
		jsquery.IsInSoThan("Loại entity không hợp lệ", storage.CacLoai...),
	}},
	chuoiKhongRong("entityId"),
}}

// yeuCauTu dựng storage.YeuCau từ thân đã kiểm; loai = dto.type hay loại route
// tự gắn.
func yeuCauTu(t jsquery.Than, loai int) storage.YeuCau {
	return storage.YeuCau{
		Loai:     loai,
		TenGoc:   t.Lay("originalName").ChuoiUTF8(),
		Mime:     t.Lay("mimeType").ChuoiWTF8(),
		Size:     t.Lay("size").So(),
		Checksum: t.Lay("checksum").ChuoiUTF8(),
	}
}
