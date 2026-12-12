// internal/catalog/shop/logo.go
//
// SP3 lát 3d.2: hai route logo của shop.controller.ts (requestLogoUpload,
// confirmLogoUpload; shop.service.ts:76-121) trên MinioService
// (platform/storage).
package shop

import (
	"context"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

const msgLogoXacNhan = "Cập nhật logo thành công"

// khoFile là phần của storage.Service mà route logo dùng.
type khoFile interface {
	KyPUT(ctx context.Context, y storage.YeuCau) (any, error)
	XacNhan(ctx context.Context, y storage.YeuCauXacNhan) (*storage.XacNhan, error)
}

func chuoiKhongRong(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan(ten + " should not be empty"),
		jsquery.IsStringThan(ten + " must be a string"),
	}}
}

// schemaLogo là RequestLogoUploadDto (dto/logo-upload.dto.ts).
var schemaLogo = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	chuoiKhongRong("originalName"),
	chuoiKhongRong("mimeType"),
	{Name: "size", Checks: []jsquery.CheckThan{
		jsquery.MinThan(1, "size must not be less than 1"),
		jsquery.IsIntThan("size must be an integer number"),
	}},
	chuoiKhongRong("checksum"),
}}

// schemaLogoXacNhan là ConfirmLogoDto.
var schemaLogoXacNhan = jsquery.SchemaThan{Fields: []jsquery.FieldThan{chuoiKhongRong("fileObjectId")}}

// cuaToiMo: findByOwnerId ⇒ 404; status banned ⇒ 403 (cùng message của
// updateMyStatus).
func (g *ghi) cuaToiMo(ctx context.Context, uid string) (catalogdb.CatalogShop, error) {
	s, err := g.cuaToi(ctx, uid)
	if err != nil {
		return s, err
	}
	if s.Status == trangThaiBanned {
		return s, errShopKhoa
	}
	return s, nil
}

// LogoURL port requestLogoUpload: kiểm shop rồi generatePresignedPutUrl với
// type SHOP_LOGO.
func (g *ghi) LogoURL(ctx context.Context, uid string, than jsquery.Than) (any, error) {
	if _, err := g.cuaToiMo(ctx, uid); err != nil {
		return nil, err
	}
	return g.kho.KyPUT(ctx, storage.YeuCau{
		Loai:     storage.LoaiLogoShop,
		TenGoc:   than.Lay("originalName").ChuoiUTF8(),
		Mime:     than.Lay("mimeType").ChuoiWTF8(),
		Size:     than.Lay("size").So(),
		Checksum: than.Lay("checksum").ChuoiUTF8(),
	})
}

// LogoXacNhan port confirmLogoUpload: confirmUpload(entity SHOP_LOGO, shop.id)
// rồi updateShopInfo({ logoUrl }) rồi audit shop.logo_updated.
func (g *ghi) LogoXacNhan(ctx context.Context, uid, fileObjectID string, ng audit.Nguon) (*Shop, error) {
	cu, err := g.cuaToiMo(ctx, uid)
	if err != nil {
		return nil, err
	}
	xn, err := g.kho.XacNhan(ctx, storage.YeuCauXacNhan{
		FileObjectID: fileObjectID, Loai: storage.LoaiLogoShop, EntityID: cu.ID.String(), UserID: uid,
	})
	if err != nil {
		return nil, err
	}
	moi, err := g.q.UpdateShopLogo(ctx, catalogdb.UpdateShopLogoParams{LogoUrl: xn.URL, Luc: g.luc(), ID: cu.ID})
	if err != nil {
		return nil, khongDong(err)
	}
	type chiLogo struct {
		LogoURL *string `json:"logoUrl"`
	}
	url := xn.URL
	g.au.Ghi(ctx, audit.Muc{UserID: uid, Action: "shop.logo_updated", EntityType: "Shop", EntityID: cu.ID.String(),
		OldValue: jsonTu(chiLogo{cu.LogoUrl}), NewValue: jsonTu(chiLogo{&url}), Nguon: ng})
	return shopTu(moi), nil
}

// logoURL: POST /shops/me/logo/upload-url ⇒ 201, msg mặc định.
func (h *handlerGhi) logoURL(w http.ResponseWriter, r *http.Request) {
	than, err := schemaLogo.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	d, err := h.logo.LogoURL(r.Context(), uid, than)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, d, "")
}

// logoXacNhan: PATCH /shops/me/logo/confirm.
func (h *handlerGhi) logoXacNhan(w http.ResponseWriter, r *http.Request) {
	than, err := schemaLogoXacNhan.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uid, err := userID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s, err := h.logo.LogoXacNhan(r.Context(), uid, than.Lay("fileObjectId").ChuoiUTF8(), audit.NguonTu(r))
	ketThuc(w, r, s, err, msgLogoXacNhan)
}
