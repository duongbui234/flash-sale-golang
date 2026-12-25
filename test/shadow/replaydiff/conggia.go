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

// MoCongHoanGia mở API hoàn tiền của MoMo (/momo/hoan) và VNPay (/vnpay/hoan) dùng
// chung cho hai bên. Không giữ trạng thái: hai chữ số cuối của số tiền chọn kịch bản
// (bảng trong congHoan). Trả lời JSON nào cũng nhả method, path, Content-Type và thân
// request, nên so raw_response là so request từng byte.
func MoCongHoanGia() *httptest.Server {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(congHoan))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.Start()
	return srv
}

// Mã trả lời của các kịch bản 20 trở đi: các mã từ chối, rồi mã không rõ.
var (
	maHoanMoMo  = []any{11, 12, 13, 20, 21, 22, 42, 1080, 1088, 1081, 7000, 9000, 99, 1001, -1, 0.5}
	maHoanVNPay = []any{"02", "03", "91", "95", "97", "94", "99", "04", "0", "", "24", 2}
)

func congHoan(w http.ResponseWriter, r *http.Request) {
	than, _ := io.ReadAll(r.Body)
	var y struct {
		Amount int64  `json:"amount"`
		VNP    string `json:"vnp_Amount"`
	}
	_ = json.Unmarshal(than, &y)
	momo := r.URL.Path == "/momo/hoan"
	kb := int(y.Amount % 100)
	tra := map[string]any{"resultCode": 0, "message": "Thành công.", "transId": 2820086739}
	ma, maHoan, msg, cacMa := "resultCode", "transId", "message", maHoanMoMo
	if !momo {
		if n := len(y.VNP); n > 4 {
			_, _ = fmt.Sscan(y.VNP[n-4:n-2], &kb)
		}
		tra = map[string]any{"vnp_ResponseCode": "00", "vnp_Message": "OK", "vnp_TransactionNo": "14422599"}
		ma, maHoan, msg, cacMa = "vnp_ResponseCode", "vnp_TransactionNo", "vnp_Message", maHoanVNPay
	}
	tra["nhan"] = fmt.Sprintf("%s %s %s %s", r.Method, r.URL.Path, r.Header.Get("Content-Type"), than)
	switch kb {
	case 1:
		w.WriteHeader(http.StatusInternalServerError)
	case 2:
		panic(http.ErrAbortHandler)
	case 3:
		time.Sleep(HanBreakerCongGia*time.Millisecond + time.Second)
	case 4:
		_, _ = io.WriteString(w, "<html>bảo trì</html>")
		return
	case 5:
		_, _ = io.WriteString(w, "null")
		return
	case 6:
		_, _ = io.WriteString(w, `[{"resultCode":0,"vnp_ResponseCode":"00"}]`)
		return
	case 7:
		delete(tra, maHoan)
	case 8:
		tra[maHoan] = nil
	case 9:
		tra[maHoan] = 1.5
	case 10:
		tra[ma], tra[msg] = cacMa[0], 5
	case 11:
		tra[ma], tra[msg] = cacMa[0], ""
	case 12:
		tra[ma] = cacMa[0]
		delete(tra, msg)
	case 13:
		delete(tra, ma)
	case 14:
		w.WriteHeader(http.StatusBadRequest)
	case 15:
		return
	case 16:
		tra[maHoan] = "a\x00b"
	case 17: // latin-1
		_, _ = w.Write([]byte("<html>b\xe3o tr\xec \xff\xe2\x82A</html>"))
		return
	case 18:
		_, _ = io.WriteString(w, "\uFEFF")
	default:
		if i := kb - 20; i >= 0 && i < len(cacMa) {
			tra[ma] = cacMa[i]
		}
	}
	_ = json.NewEncoder(w).Encode(tra)
}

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
