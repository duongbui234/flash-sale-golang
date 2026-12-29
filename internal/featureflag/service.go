package featureflag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag/internal/featureflagdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Flag là dòng FeatureFlag của Prisma: 14 field theo thứ tự model, mảng NULL
// ⇒ [] (Prisma String[] luôn là mảng), ngày ISO có ms và Z.
type Flag struct {
	ID                uuid.UUID  `json:"id"`
	Name              string     `json:"name"`
	Description       *string    `json:"description"`
	Enabled           bool       `json:"enabled"`
	RolloutPercentage int32      `json:"rolloutPercentage"`
	AllowedUserIDs    []string   `json:"allowedUserIds"`
	AllowedRoles      []string   `json:"allowedRoles"`
	ClientVisible     bool       `json:"clientVisible"`
	KillSwitch        bool       `json:"killSwitch"`
	Version           int32      `json:"version"`
	CreatedAt         httpx.Time `json:"createdAt"`
	UpdatedAt         httpx.Time `json:"updatedAt"`
	CreatedByID       uuid.UUID  `json:"createdById"`
	UpdatedByID       uuid.UUID  `json:"updatedById"`
}

func khongNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func flagTu(d featureflagdb.PlatformFeatureFlag) Flag {
	return Flag{
		ID: d.ID, Name: d.Name, Description: d.Description, Enabled: d.Enabled,
		RolloutPercentage: d.RolloutPercentage, AllowedUserIDs: khongNil(d.AllowedUserIds),
		AllowedRoles: khongNil(d.AllowedRoles), ClientVisible: d.ClientVisible, KillSwitch: d.KillSwitch,
		Version: d.Version, CreatedAt: httpx.NewTime(d.CreatedAt), UpdatedAt: httpx.NewTime(d.UpdatedAt),
		CreatedByID: d.CreatedByID, UpdatedByID: d.UpdatedByID,
	}
}

// giaTriAudit là serializeFlag của feature-flags.service.ts:166-178 (10 khoá).
func giaTriAudit(f Flag) json.RawMessage {
	b, _ := json.Marshal(struct {
		ID                uuid.UUID `json:"id"`
		Name              string    `json:"name"`
		Description       *string   `json:"description"`
		Enabled           bool      `json:"enabled"`
		RolloutPercentage int32     `json:"rolloutPercentage"`
		AllowedUserIDs    []string  `json:"allowedUserIds"`
		AllowedRoles      []string  `json:"allowedRoles"`
		ClientVisible     bool      `json:"clientVisible"`
		KillSwitch        bool      `json:"killSwitch"`
		Version           int32     `json:"version"`
	}{f.ID, f.Name, f.Description, f.Enabled, f.RolloutPercentage, f.AllowedUserIDs, f.AllowedRoles,
		f.ClientVisible, f.KillSwitch, f.Version})
	return b
}

// Lỗi nghiệp vụ, message nguyên văn của feature-flags.repository.ts.
type loiKhongThay string

func (e loiKhongThay) Error() string        { return string(e) }
func (e loiKhongThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongThay) UserMessage() string  { return string(e) }

type loiLechVersion string

func (e loiLechVersion) Error() string        { return string(e) }
func (e loiLechVersion) Is(target error) bool { return target == httpx.ErrConflict }
func (e loiLechVersion) UserMessage() string  { return string(e) }

func khongThay(name string) error { return loiKhongThay(`Feature flag "` + name + `" not found`) }

// errTruongNull: Prisma từ chối null ở cột không nullable (`Argument … must not
// be null`, PrismaClientValidationError) ⇒ 500 không ghi gì (KS3b §1.3).
var errTruongNull = errors.New("featureflag: field không nullable nhận null")

// Service là FeatureFlagsService (phần admin và bootstrap). Không L1, không
// L2 (ID-039): đọc thẳng PG.
type Service struct {
	q   *featureflagdb.Queries
	iv  *Invalidator
	au  *audit.Bo
	now func() time.Time
	log *slog.Logger
	dem *boDem // nil: không đếm
}

// NewService: now nil ⇒ clock.NowUTC; log nil ⇒ slog.Default().
func NewService(pool *pgxpool.Pool, iv *Invalidator, au *audit.Bo, now func() time.Time, log *slog.Logger) *Service {
	if now == nil {
		now = clock.NowUTC
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{q: featureflagdb.New(pool), iv: iv, au: au, now: now, log: log}
}

func (s *Service) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// List: repository.findAll() (orderBy name asc).
func (s *Service) List(ctx context.Context) ([]Flag, error) {
	ds, err := s.q.ListFlags(ctx)
	if err != nil {
		return nil, err
	}
	ra := make([]Flag, 0, len(ds))
	for _, d := range ds {
		ra = append(ra, flagTu(d))
	}
	return ra, nil
}

// Get: FeatureFlagsCache.get — vắng ⇒ nil; lỗi PG ⇒ nil kèm log (cache.get
// nuốt lỗi PG và trả null, feature-flags.cache.ts:84-88).
func (s *Service) Get(ctx context.Context, name string) (*Flag, error) {
	d, err := s.q.GetFlagByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		s.dem.docLoi()
		s.log.ErrorContext(ctx, "PG read failed", slog.String("flag", name))
		return nil, nil
	}
	f := flagTu(d)
	return &f, nil
}

// timTheoTen: repository.findByName — vắng ⇒ nil; lỗi PG ⇒ lỗi (500).
func (s *Service) timTheoTen(ctx context.Context, name string) (*Flag, error) {
	d, err := s.q.GetFlagByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f := flagTu(d)
	return &f, nil
}

func giaTriHoac[T any](t Truong[T], mac T) T {
	if t.coGiaTri() {
		return t.V
	}
	return mac
}

// Create: repository.create (giá trị `?? mặc định`), audit created, invalidate
// (version của flag, action "updated").
func (s *Service) Create(ctx context.Context, user string, in TaoFlag, ng audit.Nguon) (Flag, error) {
	tham := featureflagdb.InsertFlagParams{
		Name:              in.Name,
		Enabled:           giaTriHoac(in.Enabled, false),
		RolloutPercentage: giaTriHoac(in.Rollout, 0),
		AllowedUserIds:    khongNil(giaTriHoac(in.UserIDs, []string{})),
		AllowedRoles:      khongNil(giaTriHoac(in.Roles, []string{})),
		ClientVisible:     giaTriHoac(in.ClientVisible, false),
		KillSwitch:        giaTriHoac(in.KillSwitch, false),
		Luc:               s.luc(),
		UserID:            user,
	}
	if in.Description.coGiaTri() {
		d := in.Description.V
		tham.Description = &d
	}
	d, err := s.q.InsertFlag(ctx, tham)
	if err != nil {
		return Flag{}, err
	}
	f := flagTu(d)
	s.au.Ghi(ctx, audit.Muc{UserID: user, Action: "feature_flag.created", EntityType: "FeatureFlag",
		EntityID: f.ID.String(), NewValue: giaTriAudit(f), Nguon: ng})
	if f.KillSwitch {
		s.dem.moCongTac(f.Name)
	}
	if err := s.iv.Xoa(ctx, f.Name, int64(f.Version), "updated"); err != nil {
		return Flag{}, err
	}
	return f, nil
}

// conTro: nil khi null, &V khi có giá trị.
func conTro[T any](t Truong[T]) *T {
	if !t.coGiaTri() {
		return nil
	}
	v := t.V
	return &v
}

// Update: findByName (before) → updateMany có điều kiện version → (0 dòng)
// findByName ⇒ 404 hay 409 → findByName (after); không transaction
// (feature-flags.service.ts:99-133, repository.ts:44-74).
func (s *Service) Update(ctx context.Context, name, user string, in SuaFlag, ng audit.Nguon) (Flag, error) {
	// Prisma kiểm null ở cột NOT NULL khi dựng updateMany: lỗi trước truy vấn
	// ghi, kể cả khi flag vắng (findByName trước đó chỉ đọc).
	if in.Enabled.Null || in.Rollout.Null || in.UserIDs.Null || in.Roles.Null || in.ClientVisible.Null || in.KillSwitch.Null {
		return Flag{}, errTruongNull
	}
	before, err := s.timTheoTen(ctx, name)
	if err != nil {
		return Flag{}, err
	}
	tham := featureflagdb.UpdateFlagVersionedParams{
		SetDescription: in.Description.Co, Description: conTro(in.Description),
		SetEnabled: in.Enabled.Co, Enabled: conTro(in.Enabled),
		SetRollout: in.Rollout.Co, Rollout: conTro(in.Rollout),
		SetUserIds: in.UserIDs.Co, UserIds: khongNil(in.UserIDs.V),
		SetRoles: in.Roles.Co, Roles: khongNil(in.Roles.V),
		SetClientVisible: in.ClientVisible.Co, ClientVisible: conTro(in.ClientVisible),
		SetKillSwitch: in.KillSwitch.Co, KillSwitch: conTro(in.KillSwitch),
		UserID: user, Luc: s.luc(), Name: name, Expected: in.ExpectedVersion,
	}
	n, err := s.q.UpdateFlagVersioned(ctx, tham)
	if err != nil {
		return Flag{}, err
	}
	if n == 0 {
		hien, err := s.timTheoTen(ctx, name)
		if err != nil {
			return Flag{}, err
		}
		if hien == nil {
			return Flag{}, khongThay(name)
		}
		return Flag{}, loiLechVersion("Version mismatch: expected " + strconv.FormatInt(in.ExpectedVersion, 10) +
			", got " + strconv.Itoa(int(hien.Version)) + ". Refresh và thử lại.")
	}
	after, err := s.timTheoTen(ctx, name)
	if err != nil {
		return Flag{}, err
	}
	if after == nil {
		return Flag{}, loiKhongThay(`Feature flag "` + name + `" disappeared after update`)
	}
	m := audit.Muc{UserID: user, Action: "feature_flag.updated", EntityType: "FeatureFlag",
		EntityID: after.ID.String(), NewValue: giaTriAudit(*after), Nguon: ng}
	if before != nil {
		m.OldValue = giaTriAudit(*before)
	}
	s.au.Ghi(ctx, m)
	if after.KillSwitch {
		s.dem.moCongTac(after.Name)
	}
	if after.KillSwitch && before != nil && before.Enabled != after.Enabled {
		s.dem.doiCongTac(after.Name, after.Enabled)
		s.log.WarnContext(ctx, fmt.Sprintf("Kill switch flag %q toggled to %t by user %s", after.Name, after.Enabled, user))
	}
	if err := s.iv.Xoa(ctx, after.Name, int64(after.Version), "updated"); err != nil {
		return Flag{}, err
	}
	return *after, nil
}

// Delete: findByName (before) → deleteMany (0 dòng ⇒ 404) → before có thì
// audit deleted và invalidate với version = before.version + 1
// (feature-flags.service.ts:135-150).
func (s *Service) Delete(ctx context.Context, name, user string, ng audit.Nguon) error {
	before, err := s.timTheoTen(ctx, name)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteFlagByName(ctx, name)
	if err != nil {
		return err
	}
	if n == 0 {
		return khongThay(name)
	}
	if before == nil {
		return nil
	}
	s.au.Ghi(ctx, audit.Muc{UserID: user, Action: "feature_flag.deleted", EntityType: "FeatureFlag",
		EntityID: before.ID.String(), OldValue: giaTriAudit(*before), Nguon: ng})
	return s.iv.Xoa(ctx, name, int64(before.Version)+1, "deleted")
}
