package jsjson

import "testing"

// ChiSoMang là cửa export của chiSoMang cho internal/platform/jsquery (thứ tự
// Object.keys của key query, spec SP1 §12.4). Luật đã được kiểm với Node thật
// qua Normalize (testdata/node-json.json) và qua corpus của jsquery; test này
// khoá rằng bản export nói đúng như bản trong, kể cả ở hai biên.
func TestChiSoMang_KhopBanTrong(t *testing.T) {
	for _, key := range []string{"0", "7", "10", "4294967294", "4294967295", "4294967296", "01", "00", "-1", "1.5",
		"1e3", " 1", "", "\xd9\xa3", "9007199254740991", "99999999999"} {
		n, la := ChiSoMang(key)
		trong := chiSoMang([]byte(key))
		if la != (trong != khongPhaiChiSo) || (la && n != trong) {
			t.Errorf("ChiSoMang(%q) = (%d, %v), chiSoMang = %d", key, n, la, trong)
		}
	}
	if n, la := ChiSoMang("4294967294"); !la || n != 4294967294 {
		t.Errorf("4294967294 (2^32−2) là chỉ số mảng cuối cùng: (%d, %v)", n, la)
	}
	if _, la := ChiSoMang("4294967295"); la {
		t.Errorf("4294967295 (2^32−1) không phải chỉ số mảng")
	}
}
