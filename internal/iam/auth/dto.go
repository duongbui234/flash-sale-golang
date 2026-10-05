// internal/iam/auth/dto.go
package auth

// duLieuPhat là data của 201 refresh (auth.controller.ts:92: `return {
// accessToken, permissions }`), đúng thứ tự key. Permissions không bao giờ nil
// (rbac.QuyenCuaRole trả []string{} khi rỗng) nên JSON luôn là mảng.
type duLieuPhat struct {
	AccessToken string   `json:"accessToken"`
	Permissions []string `json:"permissions"`
}
