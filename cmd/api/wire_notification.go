package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/notification"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

func mountNotification(r chi.Router, d routerDeps, g guard.Set) {
	notification.New(notification.Deps{DB: d.Pool, Guards: g, Phat: phatCua(d), Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger}).Mount(r)
}

// taoNotificationDispatch: hai consumer notifications.dispatch.*.q (prefetch 10, lỗi ⇒ Nack
// sang DLX của exchange nguồn) ghi thông báo và xếp email trong một tx, rồi phát socket.
func taoNotificationDispatch(d routerDeps) (worker.Worker, error) {
	cs := notification.Consumers(notification.DepsPhanPhat{DB: d.Pool, Phat: phatCua(d), FrontendURL: d.Cfg.FrontendURL, Now: d.Now, Logger: d.Logger})
	return inbox.NewWorker(worker.NotificationDispatch, d.MQ, d.Pool, cs, pg.HanTxTheoEnv(d.Cfg.Env), d.Drain, d.Logger), nil
}

// taoNotificationEmail: vòng gửi thư đọc platform.email_delivery_logs. Thiếu SMTP_HOST ⇒
// không boot.
func taoNotificationEmail(d routerDeps) (worker.Worker, error) {
	c := d.Cfg
	g, err := notification.NewGuiThu(notification.DepsThu{DB: d.Pool, Now: d.Now, Logger: d.Logger,
		SMTP: notification.SMTP{Host: c.SMTPHost, Port: c.SMTPPort, User: c.SMTPUser, Pass: c.SMTPPass, From: c.MailFrom}})
	if err != nil {
		return worker.Worker{}, err
	}
	return g.Worker(d.Drain), nil
}
