package replaydiff

import (
	"fmt"
	"slices"
)

// RouteTien4b3 là các route lõi tiền của SP4b lát 3 đã port (chặng A).
var RouteTien4b3 = []string{
	"POST /api/v1/checkout/preview-discount",
}

// SoBienTheMuc4b3: số dòng của tien.muc.jsonl (scripts/probe/sinh-muc-4b3.mjs).
const SoBienTheMuc4b3 = 86

// KichBan4b3: biến thể một bước của tien.muc.jsonl.
func KichBan4b3(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		if !slices.Contains(RouteTien4b3, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route] = true
	}
	if len(ds) != SoBienTheMuc4b3 || len(routes) != len(RouteTien4b3) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc4b3, len(RouteTien4b3))
	}
	return ds, nil
}
