// cmd/api/wire_upload.go
//
// Wiring của MinioService (platform/storage) và UploadController
// (internal/upload), SP3 lát 3d.2.
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
	"github.com/ddevtk/flash-sale-golang/internal/upload"
)

// khoFile dựng MinioService từ MINIO_* (MỘT lần cho upload và logo shop; worker
// file-gc dựng bản riêng). Không dial gì lúc dựng; thiếu endpoint/bucket ⇒
// mọi lời gọi 500. Redis chỉ cron file-gc dùng (khoá).
func khoFile(d routerDeps) *storage.Service {
	c := d.Cfg
	return storage.New(storage.Deps{
		Pool: d.Pool,
		CauHinh: storage.CauHinh{Endpoint: c.MinioEndpoint, Port: c.MinioPort, SSL: c.MinioUseSSL,
			AccessKey: c.MinioAccessKey, SecretKey: c.MinioSecretKey, Bucket: c.MinioBucket},
		HTTP: d.S3HTTP, Now: d.Now, UUID: d.SinhUUID, Han: pg.HanTxTheoEnv(c.Env), Logger: d.Logger,
		Redis: d.Redis,
	})
}

func mountUpload(r chi.Router, g guard.Set, kho *storage.Service) {
	upload.New(upload.Deps{Storage: kho, Guards: g}).Mount(r)
}
