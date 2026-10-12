// internal/iam/auth/store.go
//
// Module iam/auth là phần PHÁT HÀNH của xác thực (spec SP2 §3.1, §11.3): chủ
// bảng iam.users (db/ownership.yaml); lát 2a có POST /auth/refresh và POST
// /auth/logout, lát 2b thêm login, register, lát 2c anonymize. Ký JWT, phiên
// Redis và CSRF nằm ở platform/authn, ghi audit ở platform/audit, mảng
// permissions ở iam/rbac; module này nối chúng theo đúng luồng của
// AuthService/AuthController.
//
// File này bọc code sqlc của db/query/iam/auth.sql và auth_anonymize.sql
// (ADR-004 §5 "store.go").
package auth

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// khoUser là phần iam.users mà service dùng — interface nhỏ không export
// (ADR-004 §5): unit test thay bằng kho giả.
//
// userTheoID, userTheoEmail trả (user, true, nil) khi có dòng, (_, false,
// nil) khi không có; lỗi khác — kể cả 22P02 khi id không phải uuid, hết hạn
// lấy kết nối — trả nguyên cho service (Nest: lỗi Prisma không ai bắt ⇒ 500).
// batDauDangKy mở transaction của register (lát 2b); batDauAnDanh mở
// transaction của anonymize (lát 2c).
type khoUser interface {
	userTheoID(ctx context.Context, id string) (authn.NguoiDung, bool, error)
	userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error)
	batDauDangKy(ctx context.Context, h hanTx) (txDangKy, error)
	batDauAnDanh(ctx context.Context) (txAnDanh, error)
}

// nguoiDungMK là user cho login, register: id, role và cột password nguyên
// văn (NOT NULL; có thể rỗng, "__anonymized__" hay chuỗi giữ chỗ — khopMatKhau
// coi mọi chuỗi không phải bcrypt là sai mật khẩu).
type nguoiDungMK struct {
	authn.NguoiDung
	MatKhau string
}

// txDangKy là interactive transaction `prismaServ.$transaction(async (tx) =>
// …)` của register (auth.service.ts:48-72; spec SP2 §12.1 M9, §12.3): mọi câu
// chạy trên MỘT kết nối, giữa BEGIN và COMMIT/ROLLBACK. Interface nhỏ để test
// đua P2002 và test thời hạn chèn điểm dừng (Task 8).
//   - userTheoEmail, taoUser: câu trong tx. Sau hạn ⇒ errTxHetHan, không gửi
//     SQL; sau commit/rollback ⇒ errTxDaDong.
//   - taoUser ghi luc (đổi UTC, cắt ms) vào created_at và updated_at.
//   - commit: COMMIT rồi trả kết nối; sau hạn ⇒ errTxHetHan, không gửi SQL.
//   - rollback: ROLLBACK rồi trả kết nối; idempotent — sau commit, sau
//     rollback hay sau hạn thì không làm gì, trả nil. ROLLBACK lỗi ⇒ trả lỗi
//     VÀ warn msgRollbackLoi (bên gọi được phép bỏ lỗi).
//
// Lỗi PG trả nguyên (23505 khi đua — NB-044, không map 409; 22021 khi name có
// NUL…): bên gọi rollback.
type txDangKy interface {
	userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error)
	taoUser(ctx context.Context, email, hash, ten string, luc time.Time) (authn.NguoiDung, error)
	commit(ctx context.Context) error
	rollback(ctx context.Context) error
}

// hanTx là cặp hạn của interactive transaction Prisma (spec SP2 §12.3): cho =
// maxWait (chờ lấy kết nối), tong = timeout (từ lúc BEGIN xong tới COMMIT).
type hanTx struct{ cho, tong time.Duration }

// hanTxTheoEnv: transactionOptions của PrismaService (prisma.service.ts:20-31)
// theo NODE_ENV — "production" ⇒ mặc định Prisma 7.8 (maxWait 2 s, timeout
// 5 s); khác ⇒ {maxWait 10 s, timeout 5 phút}. So đúng chữ như isProduction.
func hanTxTheoEnv(env string) hanTx {
	if env == "production" {
		return hanTx{cho: 2 * time.Second, tong: 5 * time.Second}
	}
	return hanTx{cho: 10 * time.Second, tong: 300 * time.Second}
}

var (
	// errTxHetHan: câu tx hay COMMIT sau khi tx đã quá hạn tong — không gửi
	// SQL (Prisma ném P2028 "… expired transaction") ⇒ 500.
	errTxHetHan = errors.New("auth: transaction đăng ký quá thời hạn")
	// errTxDaDong: câu tx hay COMMIT sau khi bên gọi đã commit/rollback (lỗi
	// lập trình, không có ở luồng register).
	errTxDaDong = errors.New("auth: transaction đăng ký đã đóng")
)

// henTx là bộ hẹn giờ của tx (*time.Timer của time.AfterFunc ở production).
type henTx interface{ Stop() bool }

// henThatTx: bộ hẹn giờ theo thời gian thật, như setTimeout của bộ quản lý
// transaction Prisma — không theo đồng hồ tiêm (A34 chỉ áp cho mốc ghi ra dữ
// liệu).
func henThatTx(d time.Duration, f func()) henTx { return time.AfterFunc(d, f) }

// store chạy câu trên một kết nối lấy từ pool, chờ lấy tối đa han
// (pg.HanLayKetNoi ở production): như pg.Pool{connectionTimeoutMillis:
// 10_000} của Nest (prisma.service.ts:14-19), pg-pool áp hạn cho cả chờ pool
// cạn lẫn mở kết nối mới. Service chạy dưới context.WithoutCancel (spec SP2
// A37), nên đây là hạn DUY NHẤT của việc lấy kết nối. Hạn chỉ bọc Acquire:
// câu chạy dưới ctx gốc, không hạn, như mẫu poolCoHan của search (spec SP1
// §13.A2).
//
// hen là bộ hẹn giờ của tx đăng ký: nil ⇒ henThatTx (production); test tiêm
// bộ hẹn giờ giả để hạn chạy theo thời gian ảo. log nhận warn ROLLBACK lỗi của
// tx đăng ký (msgRollbackLoi) và tx anonymize (msgRollbackLoiAD): nil ⇒
// slog.Default().
//
// hanLayAnDanh là hạn Acquire của tx anonymize: 0 ⇒ pg.HanLayKetNoi
// (production, module.go không đặt); chỉ test đặt để pool cạn không chờ 10 s.
type store struct {
	pool         *pgxpool.Pool
	han          time.Duration
	hen          func(d time.Duration, f func()) henTx
	log          *slog.Logger
	hanLayAnDanh time.Duration
}

// msgRollbackLoi: warn khi ROLLBACK của tx đăng ký lỗi — ở hạn (nguon
// hen_gio) hay do bên gọi (nguon ben_goi: defer của DangKy bỏ giá trị trả về,
// nên lỗi chỉ còn thấy qua warn này). Lỗi đó không đổi kết quả của request:
// pgx đã đóng kết nối và Release huỷ nó, transaction chết theo phiên.
const msgRollbackLoi = "auth: ROLLBACK tx đăng ký lỗi"

var _ khoUser = (*store)(nil)

// userTheoID chạy UserTheoID (db/query/iam/auth.sql). ID trả về là uuid dạng
// chuẩn của PG (chữ thường, có gạch nối), đúng chuỗi Prisma trả cho user.id;
// Role là nhãn enum iam."Role".
func (s *store) userTheoID(ctx context.Context, id string) (authn.NguoiDung, bool, error) {
	ctxHan, huy := context.WithTimeout(ctx, s.han)
	c, err := s.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return authn.NguoiDung{}, false, err
	}
	defer c.Release()
	row, err := iamdb.New(c).UserTheoID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return authn.NguoiDung{}, false, nil
	}
	if err != nil {
		return authn.NguoiDung{}, false, err
	}
	return authn.NguoiDung{ID: row.ID.String(), Role: row.Role}, true, nil
}

// userTheoEmail chạy UserTheoEmail (db/query/iam/auth.sql) trên một kết nối
// của pool, chờ lấy tối đa s.han như userTheoID (login: findUnique ngoài tx).
func (s *store) userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error) {
	ctxHan, huy := context.WithTimeout(ctx, s.han)
	c, err := s.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return nguoiDungMK{}, false, err
	}
	defer c.Release()
	return userTheoEmailKho(ctx, iamdb.New(c), email)
}

func userTheoEmailKho(ctx context.Context, q *iamdb.Queries, email string) (nguoiDungMK, bool, error) {
	row, err := q.UserTheoEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nguoiDungMK{}, false, nil
	}
	if err != nil {
		return nguoiDungMK{}, false, err
	}
	return nguoiDungMK{NguoiDung: authn.NguoiDung{ID: row.ID.String(), Role: row.Role}, MatKhau: row.Password}, true, nil
}

// batDauDangKy mở transaction của register (spec SP2 §12.3 bước 4; ID-035):
//  1. Acquire với hạn h.cho (maxWait). Quá hạn ⇒ trả lỗi, KHÔNG câu SQL nào:
//     Prisma 7.8 vẫn BEGIN muộn trên kết nối tới sau rồi trả nó về pool mà
//     không ROLLBACK (NB-056) — Go không port (ID-035). h.cho chỉ bao Acquire:
//     BEGIN chạy dưới ctx gốc, không hạn. Prisma đua maxWait với cả lấy kết
//     nối lẫn BEGIN (hẹn giờ maxWait chỉ dừng khi BEGIN xong), nên BEGIN treo
//     sau khi đã có kết nối thì Prisma ném P2028 ở maxWait, Go chờ BEGIN — lệch
//     đã chấp nhận: BEGIN không chờ khoá, chỉ treo khi Postgres treo.
//  2. BEGIN — không đặt isolation, như Prisma: READ COMMITTED mặc định của PG.
//     Lỗi ⇒ trả kết nối (kết nối hỏng thì pool huỷ), trả lỗi; không log (lỗi
//     về bên gọi ⇒ 500).
//  3. Hẹn giờ h.tong tính từ lúc BEGIN xong (s.hen; nil ⇒ time.AfterFunc).
func (s *store) batDauDangKy(ctx context.Context, h hanTx) (txDangKy, error) {
	ctxCho, huy := context.WithTimeout(ctx, h.cho)
	c, err := s.pool.Acquire(ctxCho)
	huy()
	if err != nil {
		return nil, err
	}
	tx, err := c.Begin(ctx)
	if err != nil {
		c.Release()
		return nil, err
	}
	log := s.log
	if log == nil {
		log = slog.Default()
	}
	t := &txDK{c: c, tx: tx, q: iamdb.New(tx), ctxHan: context.WithoutCancel(ctx), log: log}
	hen := s.hen
	if hen == nil {
		hen = henThatTx
	}
	// Giữ mu tới khi có t.hen: bộ hẹn giờ nổ ngay (tong rất nhỏ) thì chờ.
	t.mu.Lock()
	t.hen = hen(h.tong, t.toiHanTx)
	t.mu.Unlock()
	return t, nil
}

// txDK cài txDangKy trên một kết nối của pool. pgx.Conn không dùng đồng thời
// được, nên MỌI thao tác — bốn method và bộ hẹn giờ — đi qua mu.
//
// Tới hạn (toiHanTx, goroutine của bộ hẹn giờ): đặt toiHan TRƯỚC, rồi chờ mu —
// câu đang chạy (nếu có) trả kết quả thật cho bên gọi — rồi ROLLBACK và trả
// kết nối, không chờ service (như bộ quản lý transaction của Prisma: ROLLBACK
// xếp hàng sau câu đang chạy trên cùng kết nối). Method nào lấy được mu khi
// toiHan đã đặt mà bộ hẹn giờ chưa kịp làm thì tự làm bước đó trước (xuLyHanTx),
// nên không câu nào lọt qua sau hạn dù goroutine nào thắng mu.
type txDK struct {
	mu     sync.Mutex
	c      *pgxpool.Conn
	tx     pgx.Tx
	q      *iamdb.Queries
	hen    henTx
	ctxHan context.Context // ctx của ROLLBACK ở hạn (WithoutCancel của ctx lúc mở)
	log    *slog.Logger    // warn ROLLBACK lỗi (canhBaoRollback)
	dong   bool            // đã COMMIT/ROLLBACK, kết nối đã trả
	// toiHan: bộ hẹn giờ đã nổ (đặt trước khi chờ mu).
	toiHan atomic.Bool
	// hetHan: đã ROLLBACK vì hạn và đã trả kết nối (rollbackOHan của oracle
	// han-tx-node.jsonl). Ghi dưới mu, SAU khi trả kết nối; đọc ở đâu cũng
	// được: thấy true là ROLLBACK đã xong.
	hetHan atomic.Bool
}

var _ txDangKy = (*txDK)(nil)

// toiHanTx là hàm của bộ hẹn giờ.
func (t *txDK) toiHanTx() {
	t.toiHan.Store(true)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.xuLyHanTx()
}

// xuLyHanTx (gọi dưới mu): đã tới hạn mà tx còn mở ⇒ ROLLBACK rồi trả kết nối.
// ROLLBACK lỗi thì pgx đóng kết nối, Release huỷ nó (không trả kết nối kẹt
// trong transaction về pool — ID-035), kèm warn nguon=hen_gio.
func (t *txDK) xuLyHanTx() {
	if !t.toiHan.Load() || t.dong {
		return
	}
	t.dong = true
	if err := t.tx.Rollback(t.ctxHan); err != nil {
		t.canhBaoRollback(t.ctxHan, "hen_gio", err)
	}
	t.c.Release()
	t.hetHan.Store(true)
}

// canhBaoRollback: warn msgRollbackLoi chỉ mang nhãn cố định — nguon, SQLSTATE
// và loai của pg.NhanLoi (het_han, huy hay kiểu lỗi %T) — không chữ lỗi của
// pgx, không email hay đối số câu nào.
func (t *txDK) canhBaoRollback(ctx context.Context, nguon string, err error) {
	sqlstate, loai := pg.NhanLoi(err)
	thuocTinh := []any{slog.String("nguon", nguon), slog.String("sqlstate", sqlstate)}
	if loai != "" {
		thuocTinh = append(thuocTinh, slog.String("loai", loai))
	}
	t.log.WarnContext(ctx, msgRollbackLoi, thuocTinh...)
}

// moTx (gọi dưới mu, trước mọi câu): hạn đã tới ⇒ errTxHetHan; tx đã đóng ⇒
// errTxDaDong.
func (t *txDK) moTx() error {
	t.xuLyHanTx()
	if t.hetHan.Load() {
		return errTxHetHan
	}
	if t.dong {
		return errTxDaDong
	}
	return nil
}

func (t *txDK) userTheoEmail(ctx context.Context, email string) (nguoiDungMK, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.moTx(); err != nil {
		return nguoiDungMK{}, false, err
	}
	return userTheoEmailKho(ctx, t.q, email)
}

// taoUser chạy TaoUser: luc đổi sang UTC rồi CẮT về ms (cột timestamp(3) của
// PG tự LÀM TRÒN phần dư, Prisma gửi Date đã là ms). name luôn khác NULL
// (DTO đòi chuỗi).
func (t *txDK) taoUser(ctx context.Context, email, hash, ten string, luc time.Time) (authn.NguoiDung, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.moTx(); err != nil {
		return authn.NguoiDung{}, err
	}
	row, err := t.q.TaoUser(ctx, iamdb.TaoUserParams{
		Email: email, Password: hash, Name: &ten, Luc: luc.UTC().Truncate(time.Millisecond),
	})
	if err != nil {
		return authn.NguoiDung{}, err
	}
	return authn.NguoiDung{ID: row.ID.String(), Role: row.Role}, nil
}

func (t *txDK) commit(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.moTx(); err != nil {
		return err
	}
	t.dong = true
	t.hen.Stop()
	err := t.tx.Commit(ctx)
	t.c.Release()
	return err
}

func (t *txDK) rollback(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.xuLyHanTx()
	if t.dong {
		return nil
	}
	t.dong = true
	t.hen.Stop()
	err := t.tx.Rollback(ctx)
	if err != nil {
		t.canhBaoRollback(ctx, "ben_goi", err)
	}
	t.c.Release()
	return err
}

// txAnDanh là transaction của anonymize (spec SP2 §13.1 M6, §13.2 bước 3–7):
// SELECT, UPDATE, INSERT audit trên MỘT kết nối, giữa BEGIN và COMMIT. Nest gửi
// ba câu rời không transaction (user-anonymization.service.ts:28-60); Go gộp để
// lỗi sau UPDATE (INSERT audit lỗi, COMMIT lỗi) không để lại user đã scrub mà
// không có audit (ID-024).
//   - userChoAnDanh: (email, deleted, true, nil) khi có dòng, (_, _, false, nil)
//     khi không; lỗi PG trả nguyên (22P02 khi idTho không phải uuid).
//   - anDanhUser, ghiAuditAnDanh: luc đổi sang UTC rồi CẮT về ms (cột
//     timestamp(3) của PG tự LÀM TRÒN phần dư; Prisma gửi Date đã là ms).
//     anDanhUser trả số dòng UPDATE (0 ⇒ bên gọi coi là lỗi, như P2025).
//   - commit: COMMIT rồi trả kết nối (cả khi COMMIT lỗi: PG đã kết thúc
//     transaction).
//   - rollback: ROLLBACK rồi mới trả kết nối (ID-035); idempotent — sau commit
//     hay sau rollback thì không làm gì, trả nil.
//
// Sau commit/rollback, ba câu và commit trả errTxADDaDong, không gửi SQL. Không
// FOR UPDATE, không hẹn giờ tổng (Nest không mở interactive transaction).
// Mọi lỗi PG trả nguyên; bên gọi rollback.
type txAnDanh interface {
	userChoAnDanh(ctx context.Context, idTho string) (email string, deleted int32, co bool, err error)
	anDanhUser(ctx context.Context, idTho, emailMoi string, luc time.Time) (soDong int64, err error)
	ghiAuditAnDanh(ctx context.Context, idTho string, newValue []byte, luc time.Time) error
	commit(ctx context.Context) error
	rollback(ctx context.Context) error
}

// errTxADDaDong: câu tx hay COMMIT sau khi bên gọi đã commit/rollback (lỗi lập
// trình). Không có nó thì gọi nhầm sẽ chạy trên kết nối đã trả về pool.
var errTxADDaDong = errors.New("auth: transaction anonymize đã đóng")

// msgRollbackLoiAD: warn khi ROLLBACK của tx anonymize lỗi. Bên gọi (service,
// defer) bỏ giá trị trả về, nên lỗi chỉ còn thấy qua warn này. pgx đã đóng kết
// nối và Release huỷ nó: không kết nối nào về pool trong transaction.
const msgRollbackLoiAD = "auth: ROLLBACK tx anonymize lỗi"

// batDauAnDanh mở transaction của anonymize (spec SP2 §13.1 M6; ID-024, ID-035):
//  1. Acquire với hạn s.hanLayAnDanh (0 ⇒ pg.HanLayKetNoi = 10 s, như
//     connectionTimeoutMillis của pool PrismaPg mà mỗi câu rời của Nest chờ).
//     Quá hạn ⇒ trả lỗi, KHÔNG câu SQL nào. Hạn chỉ bọc Acquire: BEGIN và các
//     câu chạy dưới ctx gốc (service chạy dưới context.WithoutCancel).
//  2. BEGIN — không đặt isolation: READ COMMITTED mặc định của PG. Lỗi ⇒ trả
//     kết nối (kết nối hỏng thì pool huỷ), trả lỗi; không log (lỗi về bên gọi
//     ⇒ 500).
//
// Không hẹn giờ tổng: Nest không có timeout/maxWait của interactive
// transaction.
func (s *store) batDauAnDanh(ctx context.Context) (txAnDanh, error) {
	han := s.hanLayAnDanh
	if han == 0 {
		han = pg.HanLayKetNoi
	}
	ctxHan, huy := context.WithTimeout(ctx, han)
	c, err := s.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return nil, err
	}
	tx, err := c.Begin(ctx)
	if err != nil {
		c.Release()
		return nil, err
	}
	log := s.log
	if log == nil {
		log = slog.Default()
	}
	return &txAD{c: c, tx: tx, q: iamdb.New(tx), log: log}, nil
}

// txAD cài txAnDanh trên một kết nối của pool. Chỉ một goroutine (service) dùng
// một txAD, và không có bộ hẹn giờ, nên không cần mutex (khác txDK).
type txAD struct {
	c    *pgxpool.Conn
	tx   pgx.Tx
	q    *iamdb.Queries
	log  *slog.Logger
	dong bool // đã COMMIT/ROLLBACK, kết nối đã trả
}

var _ txAnDanh = (*txAD)(nil)

// userChoAnDanh chạy UserChoAnDanh (db/query/iam/auth_anonymize.sql).
func (t *txAD) userChoAnDanh(ctx context.Context, idTho string) (string, int32, bool, error) {
	if t.dong {
		return "", 0, false, errTxADDaDong
	}
	row, err := t.q.UserChoAnDanh(ctx, idTho)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	return row.Email, row.Deleted, true, nil
}

// anDanhUser chạy AnDanhUser: email ẩn danh, name 'Deleted User', phone và
// avatar NULL, password '__anonymized__', deleted 1, status 0, updated_at =
// luc (UTC, cắt ms) — đủ tám cột của user.update (spec SP2 §4.4).
func (t *txAD) anDanhUser(ctx context.Context, idTho, emailMoi string, luc time.Time) (int64, error) {
	if t.dong {
		return 0, errTxADDaDong
	}
	return t.q.AnDanhUser(ctx, iamdb.AnDanhUserParams{
		Email: emailMoi, Luc: luc.UTC().Truncate(time.Millisecond), ID: idTho,
	})
}

// ghiAuditAnDanh chạy GhiAuditAnDanh: user_id = idTho PG tự chuẩn hoá,
// entity_id = idTho nguyên văn, new_value = newValue dạng text (PG parse
// jsonb), created_at = luc (UTC, cắt ms).
func (t *txAD) ghiAuditAnDanh(ctx context.Context, idTho string, newValue []byte, luc time.Time) error {
	if t.dong {
		return errTxADDaDong
	}
	return t.q.GhiAuditAnDanh(ctx, iamdb.GhiAuditAnDanhParams{
		ID: idTho, IDTho: idTho, NewValue: string(newValue), Luc: luc.UTC().Truncate(time.Millisecond),
	})
}

func (t *txAD) commit(ctx context.Context) error {
	if t.dong {
		return errTxADDaDong
	}
	t.dong = true
	err := t.tx.Commit(ctx)
	t.c.Release()
	return err
}

// rollback: ROLLBACK lỗi ⇒ pgx đóng kết nối, Release huỷ nó, kèm warn
// msgRollbackLoiAD chỉ mang nhãn cố định (sqlstate, loai của pg.NhanLoi).
func (t *txAD) rollback(ctx context.Context) error {
	if t.dong {
		return nil
	}
	t.dong = true
	err := t.tx.Rollback(ctx)
	if err != nil {
		sqlstate, loai := pg.NhanLoi(err)
		thuocTinh := []any{slog.String("sqlstate", sqlstate)}
		if loai != "" {
			thuocTinh = append(thuocTinh, slog.String("loai", loai))
		}
		t.log.WarnContext(ctx, msgRollbackLoiAD, thuocTinh...)
	}
	t.c.Release()
	return err
}
