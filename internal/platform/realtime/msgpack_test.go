package realtime

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Ba gói bắt từ @socket.io/redis-adapter 8.3.0 thật của Nest (2026-12-26, uid WHLSXf).
func TestGoi_DungByteNest(t *testing.T) {
	for _, tc := range []struct {
		sk  SuKien
		hex string
	}{
		{SuKien{Phong: "user:u1", Ten: "checkout_ready", DuLieu: Doi{{"campaignId", "c1"}, {"expiresInSeconds", int64(300)}, {"message", "Đến lượt"}}},
			"93a657484c53586683a47479706502a46461746192ae636865636b6f75745f726561647983aa63616d706169676e4964a26331b065787069726573496e5365636f6e6473cd012ca76d657373616765aec490e1babf6e206cc6b0e1bba374a36e7370ab2f666c6173682d73616c6583a5726f6f6d7391a7757365723a7531a665786365707490a5666c61677380"},
		{SuKien{Phong: "campaign:c1", Ten: "stock_update", DuLieu: Doi{{"campaignId", "c1"},
			{"stocks", Doi{{"a", float64(5)}, {"b", float64(0)}, {"c", float64(-2)}, {"d", float64(70000)}}}, {"updatedAt", "2026-12-26T00:00:00.000Z"}}},
			"93a657484c53586683a47479706502a46461746192ac73746f636b5f75706461746583aa63616d706169676e4964a26331a673746f636b7384a16105a16200a163fea164ce00011170a9757064617465644174b8323032362d31322d32365430303a30303a30302e3030305aa36e7370ab2f666c6173682d73616c6583a5726f6f6d7391ab63616d706169676e3a6331a665786365707490a5666c61677380"},
		{SuKien{Phong: "campaign:c1", Ten: "queue_position", DuLieu: Doi{{"totalInQueue", int64(128)}, {"lastBatchSize", int64(50)}}},
			"93a657484c53586683a47479706502a46461746192ae71756575655f706f736974696f6e82ac746f74616c496e5175657565cc80ad6c617374426174636853697a6532a36e7370ab2f666c6173682d73616c6583a5726f6f6d7391ab63616d706169676e3a6331a665786365707490a5666c61677380"},
	} {
		if got := hex.EncodeToString(goi("WHLSXf", "/flash-sale", tc.sk)); got != tc.hex {
			t.Errorf("%s:\n %s\nmuốn\n %s", tc.sk.Ten, got, tc.hex)
		}
	}
}

// Kỳ vọng của notepack.io (scripts/probe/p-msgpack.mjs), không sửa tay.
func TestMaHoa_KhopNotepack(t *testing.T) {
	raw, err := os.ReadFile("testdata/msgpack.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for sc := bufio.NewScanner(bytes.NewReader(raw)); sc.Scan(); n++ {
		var d struct {
			Loai, GT, Sha256 string
			N, Dai           int
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		var v any
		switch d.Loai {
		case "so":
			f, err := strconv.ParseFloat(d.GT, 64)
			if err != nil {
				t.Fatal(err)
			}
			v = f
			if f == math.Trunc(f) && !math.IsInf(f, 0) {
				kiemMaHoa(t, d.Loai+" int64 "+d.GT, maHoa(nil, int64(f)), d.Dai, d.Sha256)
			}
		case "chuoi":
			v = strings.Repeat("a", d.N)
		case "chuoiViet":
			v = "Đến lượt bạn! 😀"
		case "mang":
			ds := make([]any, d.N)
			for i := range ds {
				ds[i] = int64(7)
			}
			v = ds
		case "doi":
			ds := make(Doi, d.N)
			for i := range ds {
				ds[i] = Cap{"k" + strconv.Itoa(i), int64(i)}
			}
			v = ds
		case "ngay":
			ms, err := strconv.ParseInt(d.GT, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			v = time.UnixMilli(ms)
		case "dung", "sai":
			v = d.Loai == "dung"
		case "null":
			v = nil
		default:
			t.Fatalf("loại lạ %q", d.Loai)
		}
		kiemMaHoa(t, d.Loai+" "+d.GT+strconv.Itoa(d.N), maHoa(nil, v), d.Dai, d.Sha256)
	}
	if n < 66 {
		t.Fatalf("corpus chỉ có %d dòng", n)
	}
}

func kiemMaHoa(t *testing.T, ten string, b []byte, dai int, sha string) {
	t.Helper()
	h := sha256.Sum256(b)
	if len(b) != dai || hex.EncodeToString(h[:]) != sha {
		t.Errorf("%s: %d byte (% x…), muốn %d byte", ten, len(b), b[:min(len(b), 12)], dai)
	}
}
