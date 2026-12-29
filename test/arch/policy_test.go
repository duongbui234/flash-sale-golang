package arch

// File này là DỮ LIỆU của ADR-004 (docs/adr/004-bo-cuc-thu-muc.md) ở dạng
// máy đọc được: context nào tồn tại, DAG giữa chúng, allowlist cạnh chéo
// module, ngoại lệ. Logic của luật nằm ở rules_test.go và KHÔNG cần sửa khi
// kiến trúc đổi — đổi kiến trúc = sửa ADR + sửa file này trong cùng một PR.
// Vì vậy file này đáng có dòng CODEOWNERS riêng.

// contextADR004 liệt kê context nghiệp vụ theo ADR-004 §4. Context = thư mục
// con trực tiếp của internal/, trừ platform, events, health, proxy.
//
// Giá trị true: context NHIỀU module — internal/<ctx>/ chỉ để gom nhóm (§3.1),
// module nằm ở internal/<ctx>/<module>/, sqlc riêng vùng ở
// internal/<ctx>/internal/. Giá trị false: context MỘT module —
// internal/<ctx>/ chính là module.
//
// Thư mục internal/<x> không có ở đây ⇒ luật bo-cuc đỏ: phải thêm context
// vào ADR + map này (và DAG nếu nó phụ thuộc context khác) TRƯỚC khi tạo.
var contextADR004 = map[string]bool{
	"iam":       true,
	"catalog":   true,
	"marketing": true,
	"trading":   true,

	"flashsale":    false,
	"search":       false,
	"notification": false,
	"featureflag":  false,
	"upload":       false,
}

// dagADR004 là DAG giữa các context, chép từ ADR-004 §4 ("mũi tên đọc là
// được phép import"). Đầu mút là <context> (cả context) hoặc
// <context>/<module> (đúng một module). Cạnh KHÔNG bắc cầu: flashsale →
// trading và trading → marketing/voucher KHÔNG cho flashsale import voucher.
//
// Hai cạnh ngầm của ADR không nằm ở đây vì được luật xử lý riêng:
// "mọi context ──► platform, events" (luôn được) và "platform ──► events
// (chỉ vậy)" (luật L1).
var dagADR004 = []Canh{
	{Tu: "flashsale", Den: "trading"},
	{Tu: "flashsale", Den: "catalog/stock"},
	{Tu: "flashsale", Den: "featureflag"},
	{Tu: "trading", Den: "marketing/voucher"},
	{Tu: "trading", Den: "catalog/stock"},
	{Tu: "iam/sellerapp", Den: "catalog/shop"},
	{Tu: "search", Den: "catalog/productview"},
}

// allowlistADR004: mọi cạnh import CHÉO MODULE (kể cả bên trong một context,
// ADR-004 §3.7) phải khai ở đây, mức module, kèm lý do. Cạnh chéo context
// còn phải được dagADR004 cho phép. Cạnh khai mà không còn import nào dùng
// ⇒ đỏ (allowlist không được mục dần).
var allowlistADR004 = []Canh{
	{Tu: "catalog/product", Den: "catalog/productview", LyDo: "S23 (spec SP1 §11.B): route detail GET /products/{idOrSlug} " +
		"lấy 25 key đầu từ catalog.product_view, bảng của catalog/productview — luật (c) cấm product gọi method sinh " +
		"từ productview.sql, nên product import productview.Reader, đúng như ProductController của Nest import " +
		"ProductViewRepository (product.controller.ts:15). Một chiều; productview không import product"},
	{Tu: "search", Den: "catalog/productview", LyDo: "SP4a Task 11 (spec SP4 §4.5–§4.6): worker search-sync và " +
		"search-category-moved đọc catalog.product_view để đánh index ES — SearchSyncService và SearchBackfillService " +
		"của Nest tiêm ProductViewRepository (findById, findAllCursor), nên search dùng productview.Reader " +
		"(ChoIndexTheoID, FindAllCursorChoIndex) thay vì tự viết lại câu của module chủ. Một chiều; productview " +
		"không import search"},
	{Tu: "iam/auth", Den: "iam/rbac", LyDo: "spec SP2 §3.2, A30 (lát 2a Task 9): refresh (2a), login, register (2b) " +
		"trả permissions — AuthService gọi AuthzService.getPermissionsForRole (auth.service.ts:247), nên " +
		"iam/auth import rbac.Module (QuyenCuaRole) và giữ nó qua interface nhỏ quyen ở phía dùng. Một chiều; " +
		"rbac không import auth"},
	{Tu: "trading/checkout", Den: "marketing/voucher", LyDo: "spec SP4b §7.1 (lát 3): preview-discount và đặt hàng kiểm mã, " +
		"tính giảm giá và trừ lượt mã bằng voucher.GiamGia — CheckoutController và CheckoutService của Nest tiêm " +
		"VoucherService. Một chiều; voucher không import trading"},
	{Tu: "trading/checkout", Den: "trading/cart", LyDo: "spec SP4b §7.1 (lát 3): đặt hàng lấy hay tạo giỏ, đọc dòng đã chọn " +
		"và kiểm lại giỏ bằng cart.MuaHang — CheckoutService của Nest tiêm CartService và CartValidationService. " +
		"Một chiều; cart không import checkout"},
	{Tu: "trading/checkout", Den: "trading/order", LyDo: "SP4b lát 3: POST /checkout trả đơn thô của Prisma, cùng dạng JSON với " +
		"GET /orders — dùng order.Don và order.DungDon thay vì chép lại. Một chiều; order không import checkout"},
	{Tu: "trading/checkout", Den: "trading/saga", LyDo: "spec SP4b §7.1 (lát 3): đặt hàng xong mở dòng saga_states bằng saga.Bat — " +
		"OrderSagaOrchestrator của Nest nghe OrderPlacedEvent mà CheckoutService phát. Một chiều; saga không import checkout"},
	{Tu: "trading/checkout", Den: "catalog/stock", LyDo: "spec SP4b §7.1 (lát 3): giữ kho trong tx tạo đơn bằng stock.Giu — " +
		"CheckoutService của Nest tiêm StockService. Một chiều; stock không import trading"},
	{Tu: "trading/order", Den: "catalog/stock", LyDo: "spec SP4b §7.1 (lát 4): đơn COMPLETED chốt kho đã bán bằng stock.BanXong trong " +
		"tx chuyển trạng thái — OrderService của Nest tiêm StockService (order.service.ts:128). Một chiều; stock không import trading"},
	{Tu: "flashsale", Den: "catalog/stock", LyDo: "spec SP5 §4, §7.1 (lát 2): consumer order.cancelled trả kho của đơn thường bằng " +
		"stock.Tra trong tx khử trùng — StockReservationConsumer của Nest tiêm cả StockService lẫn " +
		"FlashSaleInventorySyncService. Một chiều; stock không import flashsale"},
	{Tu: "flashsale", Den: "trading/order", LyDo: "spec SP5 §4, §7.1 (lát 4): POST purchase trả đơn thô của Prisma kèm items, " +
		"cùng dạng JSON với GET /orders — dùng order.Don và order.DungDon thay vì chép lại (FlashSaleOrderService của Nest " +
		"trả thẳng kết quả order.create). Một chiều; order không import flashsale"},
	{Tu: "trading/payment", Den: "trading/order", LyDo: "spec SP4b §7.1 (lát 3): webhook chuyển đơn của nhóm sang PAID hay " +
		"CANCELLED trong tx của payment bằng order.Chuyen — PaymentService của Nest tiêm OrderService " +
		"(payment.service.ts:425). Một chiều; order không import payment"},
	{Tu: "trading/payment", Den: "marketing/voucher", LyDo: "spec SP4b §7.1 (lát 5): hoàn đủ cả payment thì trả lại lượt mã bằng " +
		"voucher.GiamGia.Nha trong tx của payment — PaymentService của Nest tiêm VoucherService " +
		"(payment.service.ts:1005). Một chiều; voucher không import trading"},
	{Tu: "trading/refund", Den: "trading/payment", LyDo: "spec SP4b §7.1 (lát 5): duyệt yêu cầu hoàn gọi payment.HoanTien — " +
		"RefundService của Nest tiêm PaymentService (refund.service.ts:27). Một chiều; payment không import refund"},
}

// ngoaiLeADR004: chỗ vi phạm một luật mà có chủ đích. Khoá là cặp (Luat,
// ChoNao) so bằng chuỗi — KHÔNG phải từng vi phạm. ChoNao là THƯ MỤC package
// với L1-platform, L3-allowlist, L3-dag, L4-events, platformdb, mirror
// (shadowproxy luôn là cmd/shadowproxy); là FILE với L5-handler, L5-kieu,
// L6-squirrel, L6-sql và bo-cuc (trừ lỗi "thư mục chưa khai":
// internal/<ctx>). Vì vậy một ngoại lệ miễn MỌI vi phạm của luật đó ở
// package/file ấy, kể cả vi phạm thêm vào sau. Luật policy không miễn được.
// Ngoại lệ không còn khớp vi phạm nào ⇒ đỏ.
//
// Rỗng có chủ đích: internal/health (code SP0 duy nhất từng vi phạm luật
// handler) đã được tách — phần chạm DB nằm ở checks.go/module.go, handler.go
// chỉ còn HTTP (ADR-004 §3). Thêm ngoại lệ = một quyết định kiến trúc, phải
// ghi LyDo và được duyệt như sửa ADR.
var ngoaiLeADR004 = []NgoaiLe{}

// moduleADR004: danh sách ĐÓNG mọi module hợp lệ (ADR-004 §4, §8.4) — module
// đã có thư mục và module tương lai khai tường minh. owner/writers/readers
// trong db/ownership.yaml phải nằm ở đây: gõ nhầm (catalog/prodcut) đỏ ngay,
// không phải chờ query đầu tiên của module đó bị luật (c) từ chối. Context một
// module ghi đúng tên context; platform/<x> là cơ chế dùng chung ở
// internal/platform/<x>/. Thêm module = sửa ADR-004 §4 + danh sách này trong
// cùng PR.
var moduleADR004 = []string{
	// Bảng ánh xạ 27 module NestJS → Go (ADR-004 §4).
	"catalog/category", "catalog/shop", "catalog/product", "catalog/productview", "catalog/review",
	"catalog/productimage", "catalog/stock",
	"iam/auth", "iam/rbac", "iam/sellerapp",
	"marketing/voucher",
	"trading/cart", "trading/checkout", "trading/order", "trading/payment", "trading/refund", "trading/saga",
	"flashsale", "search", "notification", "featureflag", "upload",

	// platform: SP0 đã có thư mục.
	"platform/authn", "platform/clock", "platform/config", "platform/es", "platform/httpx", "platform/lifecycle",
	"platform/log", "platform/middleware", "platform/mq", "platform/obs", "platform/pg", "platform/platformdb",
	"platform/redis",
	// platform: SP1 lát 1a (spec SP1 §4.3, §7.3, §7.4).
	"platform/mirror", "platform/ratelimit", "platform/guard",
	// platform: SP1 lát 1b.2 (spec SP1 §11.B): chuẩn hoá jsonb theo
	// JSON.parse/JSON.stringify. Không sở hữu bảng, không có file query.
	"platform/jsjson",
	// platform: SP1 lát 1c.1 (spec SP1 §12.4): query string và DTO query theo
	// querystring + ValidationPipe của Nest. Không sở hữu bảng, không có file query.
	"platform/jsquery",
	// platform: SP1 lát 1d.2 (spec SP1 §13.B "Breaker", S41, S44): máy trạng
	// thái opossum 8.5.0 cho lời gọi ES của /search. Không sở hữu bảng, không
	// có file query.
	"platform/breaker",
	// platform: SP2 lát 2a, spec SP2 §5.3: body-parser JSON của Express; không
	// sở hữu bảng, không có file query.
	"platform/jsbody",
	// platform: tương lai (ADR-004 §4 cây thư mục và bảng ánh xạ).
	"platform/pagination", "platform/storage", "platform/audit", "platform/inbox", "platform/authz",
	"platform/idempotency", "platform/outbox", "platform/jobs",
}

// moduleGoiNgoaiCay: module (cùng dạng id với tên file query) của package Go
// gọi method sqlc mà KHÔNG nằm dưới internal/<ctx>/<module>/,
// internal/<ctx một module>/ hay internal/platform/<x>/. Luật ownership (c)
// theo method sinh cần biết module của bên gọi. Chỉ internal/health: nó gọi
// HealthPing, sinh từ db/query/platform/health.sql (health được import
// platformdb, ADR-004 §5 luật 8), nên module của nó là platform/health.
var moduleGoiNgoaiCay = map[string]string{relHealth: "platform/health"}

// policyADR004 gom dữ liệu trên thành Policy cho test chạy trên repo thật.
func policyADR004() Policy {
	return Policy{
		Contexts:  contextADR004,
		DAG:       dagADR004,
		Allowlist: allowlistADR004,
		NgoaiLe:   ngoaiLeADR004,
	}
}

// Đường dẫn cố định theo cây ADR-004 §4 (tương đối so với gốc module).
const (
	relPlatform    = "internal/platform"
	relEvents      = "internal/events"
	relHealth      = "internal/health"
	relProxy       = "internal/proxy"
	relTest        = "test"
	relTestAuth    = "test/testauth"
	relCmd         = "cmd"
	relInternal    = "internal"
	relShadowProxy = "cmd/shadowproxy"

	// relPlatformPG là wrapper pool Postgres của module. Handler không được
	// import nó (ADR-004 §5 luật 5), shadowproxy không được phụ thuộc nó (luật 9).
	relPlatformPG = "internal/platform/pg"

	// relPlatformDB là chỗ mới của db/gen (ADR-004 §4, §7). Chỉ platform/** và
	// health được import nó — ADR-004 §5 luật 8 (luật 2 chỉ nói về <ctx>db,
	// thứ compiler tự ép qua internal/). Compiler KHÔNG ép được platformdb:
	// nó nằm ngay dưới internal/ của gốc nên mọi package trong module đều
	// import được.
	relPlatformDB = "internal/platform/platformdb"

	// fileDynamic là file DUY NHẤT được import squirrel (ADR-004 §5 luật 6,
	// spec §7.6 — ranh giới injection).
	fileDynamic    = "store_dynamic.go"
	importSquirrel = "github.com/Masterminds/squirrel"
)

// importNoiBoSquirrel: thư viện bên trong của squirrel v1.5.4 (builder của
// SelectBuilder… là builder.Builder trên map bất biến của ps). Không file
// nào được import: builder.Set(b, "Limit", s) ghi thẳng chữ SQL vào builder —
// ADR-004 §5 luật 6.
var importNoiBoSquirrel = []string{"github.com/lann/builder", "github.com/lann/ps"}

// platformDBDuocImport: các cây thư mục được import relPlatformDB.
var platformDBDuocImport = []string{relPlatform, relHealth}

// relMirror: cờ "request này là bản mirror của shadowproxy" (spec SP1 §4).
const relMirror = "internal/platform/mirror"

// mirrorDuocImport: ĐÚNG các package được import relMirror (spec SP1 §4.3),
// so khớp chính xác (gói con của các package này KHÔNG được). File _test.go
// của chính mirror được miễn. Lý do khoá: cờ mirror là cách DUY NHẤT để Go
// chạy khác đi giữa shadow và thật; nếu nó được đọc ở chỗ không ai ngờ thì
// "0 diff" không còn chứng minh được gì. Từ lát 1d thêm "internal/search"
// (bỏ INSERT search_log, bỏ cache khi mirror — spec §4.4).
var mirrorDuocImport = []string{
	"internal/platform/middleware", // AccessLog gắn attr mirror
	"internal/platform/obs",        // label mirror của metric
	"internal/platform/ratelimit",  // bỏ ZADD khi mirror
	"cmd/api",                      // wiring + router_test khoá proxy.MirrorHeader == mirror.Header
	"internal/search",              // bỏ cache, khoá khi mirror; chỉ GET key popular v1 (spec §13.A, S4, S33)
}

// shadowProxyCam: cmd/shadowproxy không được phụ thuộc (kể cả gián tiếp) các
// package này (và gói con), cũng như bất kỳ context nào — ADR-004 §5 luật 9.
// Lý do: proxy là đường cutover VÀ rollback của cả cuộc di trú (spec §6.1,
// cmd/shadowproxy/main.go). Lỗi Postgres/Redis/RabbitMQ/Elasticsearch hay một
// bug nghiệp vụ không được phép kéo chết cả đường rollback.
var shadowProxyCam = []string{
	relPlatformPG,
	"internal/platform/redis",
	"internal/platform/mq",
	"internal/platform/es",
}

// shadowProxyCanImport: cmd/shadowproxy và bao đóng phụ thuộc của nó KHÔNG
// được import package ngoài module có đường dẫn BẮT ĐẦU bằng một tiền tố ở
// đây (ADR-004 §5 luật 9). So bằng strings.HasPrefix thuần, không đòi ranh
// giới "/": module anh em cùng tiền tố — thường là wrapper của driver, vd
// github.com/jackc/pgx-shopspring-decimal — cũng bị cấm.
var shadowProxyCanImport = []string{
	"github.com/jackc/pgx",
	"github.com/redis/go-redis",
	"github.com/rabbitmq/amqp091-go",
	"github.com/elastic/go-elasticsearch",
}

// eventsDuocImport: ngoài stdlib, internal/events (package lá, ADR-004 §3.6)
// chỉ được import đúng các module này.
var eventsDuocImport = []string{
	"github.com/google/uuid",
	"github.com/shopspring/decimal",
}
