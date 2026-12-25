package replaydiff

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"time"
)

// HanBreakerCongGia là RESILIENCE_MOMO_CHARGE_TIMEOUT_MS (ms) của hai bên khi
// chạy với MoCongGia; kịch bản "chậm" trả lời muộn hơn nó.
const HanBreakerCongGia = 1500

// MoCongGia mở endpoint tạo payment của MoMo dùng chung cho hai bên. Không giữ
// trạng thái: kịch bản chọn theo amount của request (100001 không payUrl, 100041
// mã 41…). Lượt thành công nhả method, path, Content-Type và thân request vào
// payUrl, nên so thân trả lời và raw_response là so request từng byte.
func MoCongGia() *httptest.Server {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(congGia))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.Start()
	return srv
}

func congGia(w http.ResponseWriter, r *http.Request) {
	than, _ := io.ReadAll(r.Body)
	var y struct {
		Amount    int64  `json:"amount"`
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(than, &y)
	url := fmt.Sprintf("https://momo.thu/pay?%s %s %s&than=%s", r.Method, r.URL.Path, r.Header.Get("Content-Type"), base64.RawURLEncoding.EncodeToString(than))
	tra := map[string]any{"partnerCode": "MOMOTHU", "requestId": "RQ-" + y.RequestID, "resultCode": 0, "message": "Thành công.", "payUrl": url}
	switch y.Amount {
	case 100001:
		delete(tra, "payUrl")
	case 100002:
		_, _ = io.WriteString(w, "<html>bảo trì</html>")
		return
	case 100003:
		_, _ = io.WriteString(w, "null")
		return
	case 100004:
		select {
		case <-r.Context().Done():
		case <-time.After(HanBreakerCongGia*time.Millisecond + time.Second):
		}
	case 100005:
		panic(http.ErrAbortHandler)
	case 100006:
		delete(tra, "requestId")
	case 100007:
		tra["requestId"] = ""
	case 100008:
		tra["payUrl"] = ""
	case 100041:
		tra["resultCode"] = 41
	case 100042:
		tra["resultCode"] = 1001
	case 100043:
		tra["resultCode"] = "0"
	case 100500:
		w.WriteHeader(http.StatusInternalServerError)
	}
	_ = json.NewEncoder(w).Encode(tra)
}
