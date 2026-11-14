package featureflag

import (
	"context"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

func (s *Service) Bootstrap(ctx context.Context, d authn.DanhTinh) (map[string]bool, []string, error) {
	flags, err := s.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	values := make(map[string]bool)
	names := []string{}
	for _, f := range flags {
		if f.ClientVisible {
			value, err := danhGia(&f, d)
			if err != nil {
				return nil, nil, err
			}
			values[f.Name] = value
			names = append(names, f.Name)
		}
	}
	return values, names, nil
}
