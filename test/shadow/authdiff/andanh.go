package authdiff

// Dòng iam.users của golden offline và authdiff anonymize (SP2 lát 2c, spec
// SP2 §10.3 mục "DB", §13.4.3 "dbSauAnDanh", §13.4.4; hợp đồng 2c §2 Task 9,
// Task 10). Anonymize ghi hai cột mà login/register không chạm — phone,
// avatar (user-anonymization.service.ts:38-39 đặt về NULL) — nên dòng đọc về
// cần hai cột đó ngoài mọi cột của DongUser. Đọc THEO id (nanNhan dạng chuẩn),
// không theo email: email của nạn nhân đổi thành email ẩn danh sau khi scrub,
// nên không tra lại được bằng email.
//
// Bản JS của DocUserTheoID nằm ở scripts/probe/p-auth-offline.mjs (docUserAD):
// golden ghi dbSauAnDanh của phía Nest, replay so với DocUserTheoID của phía
// Go bằng SoDongUserAD.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DongUserAD là một dòng iam.users đủ cột cho anonymize: DongUser cộng phone,
// avatar. JSON phẳng: …,"createdAt","updatedAt","phone","avatar".
type DongUserAD struct {
	DongUser
	Phone  *string `json:"phone"`
	Avatar *string `json:"avatar"`
}

// cauDocUserAD: dòng iam.users của một id (dạng chuẩn), đủ cột cho anonymize —
// như cauDocUser cộng phone, avatar.
const cauDocUserAD = `SELECT id::text, email, name, role::text, status, deleted, password, created_at, updated_at,
  phone, avatar FROM iam.users WHERE id = $1::text::uuid ORDER BY id`

// DocUserTheoID đọc dòng iam.users có id (0 hay 1 dòng: id là khoá chính),
// password ở dạng ChuanMatKhauAD với mật khẩu thử matKhauThu. created_at,
// updated_at (timestamp không múi giờ) đọc ra UTC. Dùng cho anonymize: dòng
// nạn nhân sau request đích tra theo nanNhan, kể cả khi path dùng dạng hoa hay
// không parse được (key Redis theo path thô, nhưng DB tra theo id chuẩn).
func DocUserTheoID(ctx context.Context, pool *pgxpool.Pool, id, matKhauThu string) ([]DongUserAD, error) {
	rows, err := pool.Query(ctx, cauDocUserAD, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []DongUserAD
	for rows.Next() {
		var d DongUserAD
		var hash string
		if err := rows.Scan(&d.ID, &d.Email, &d.Name, &d.Role, &d.Status, &d.Deleted, &hash, &d.CreatedAt, &d.UpdatedAt,
			&d.Phone, &d.Avatar); err != nil {
			return nil, err
		}
		d.MatKhau = ChuanMatKhauAD(hash, matKhauThu)
		d.CreatedAt, d.UpdatedAt = d.CreatedAt.UTC(), d.UpdatedAt.UTC()
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

// cauDocAuditAnDanh: dòng audit user.anonymized theo entity_id (userId THÔ) —
// anonymize ghi correlation_id NULL (user-anonymization.service.ts:49-60), nên
// tra theo (action, entity_id). Thứ tự ghi (id là uuid v7).
const cauDocAuditAnDanh = `SELECT user_id::text, action, entity_type, entity_id, new_value::text, ip_address, user_agent,
  correlation_id, created_at FROM platform.audit_logs WHERE action = 'user.anonymized' AND entity_id = $1 ORDER BY created_at, id`

// DocAuditAnDanh đọc các dòng audit user.anonymized của một entity_id (userId
// thô). Anonymize ghi audit đồng bộ trong transaction, nên không chờ. Dùng cho
// golden offline (Task 9) và authdiff (Task 10) anonymize.
func DocAuditAnDanh(ctx context.Context, pool *pgxpool.Pool, entityID string) ([]DongAudit, error) {
	rows, err := pool.Query(ctx, cauDocAuditAnDanh, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []DongAudit
	for rows.Next() {
		var d DongAudit
		var nv *string
		if err := rows.Scan(&d.UserID, &d.Action, &d.EntityType, &d.EntityID, &nv, &d.IPAddress, &d.UserAgent,
			&d.CorrelationID, &d.CreatedAt); err != nil {
			return nil, err
		}
		if nv != nil {
			d.NewValue = json.RawMessage(*nv)
		}
		d.CreatedAt = d.CreatedAt.UTC()
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

// SoDongUserAD so hai danh sách dòng iam.users theo thứ tự, mọi cột của
// DongUser (SoDongUser) cộng phone, avatar (spec SP2 §10.3 "DB"). Rỗng = khớp.
func SoDongUserAD(nest, goD []DongUserAD) []string {
	var lech []string
	if len(nest) != len(goD) {
		lech = append(lech, fmt.Sprintf("iam.users: Nest %d dòng, Go %d dòng", len(nest), len(goD)))
	}
	for i := range min(len(nest), len(goD)) {
		lech = append(lech, SoDongUser([]DongUser{nest[i].DongUser}, []DongUser{goD[i].DongUser})...)
		for _, c := range []struct {
			ten  string
			a, b *string
		}{{"phone", nest[i].Phone, goD[i].Phone}, {"avatar", nest[i].Avatar, goD[i].Avatar}} {
			if (c.a == nil) != (c.b == nil) || (c.a != nil && *c.a != *c.b) {
				lech = append(lech, fmt.Sprintf("iam.users[%d] %s: Nest %s, Go %s", i, c.ten, chuoiNull(c.a), chuoiNull(c.b)))
			}
		}
	}
	return lech
}

// MatKhauAnDanh: password Nest và Go ghi khi scrub nạn nhân anonymize
// (user-anonymization.service.ts; iamdb AnDanhUser).
const MatKhauAnDanh = "__anonymized__"

// ChuanMatKhauAD: MatKhauChuan của password dòng nạn nhân anonymize (B2-M1 của
// review lát 2c) — đúng MatKhauAnDanh ⇒ PhienBan "anonymized" (dạng riêng, V2
// và V3 phân biệt scrub đúng với scrub ghi chuỗi khác); còn lại như
// ChuanMatKhau (chuỗi khác không phải bcrypt vẫn "khac", không lộ nguyên văn).
func ChuanMatKhauAD(hash, matKhauThu string) MatKhauChuan {
	if hash == MatKhauAnDanh {
		return MatKhauChuan{PhienBan: "anonymized"}
	}
	return ChuanMatKhau(hash, matKhauThu)
}
