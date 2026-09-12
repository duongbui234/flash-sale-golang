package redis

import "fmt"

type keyBuilder struct{}

// Keys là nơi DUY NHẤT được ghép key Redis. Mọi key ở đây phải khớp tuyệt đối
// với NestJS (auth.service.ts, rate-limit.guard.ts, throttler/).
var Keys = keyBuilder{}

func (keyBuilder) Session(sid string) string         { return "session:" + sid }
func (keyBuilder) RefreshToken(sid string) string    { return "refresh_token:" + sid }
func (keyBuilder) BlocklistSID(sid string) string    { return "blocklist:sid:" + sid }
func (keyBuilder) UserSessions(userID string) string { return "user_sessions:" + userID }

func (keyBuilder) RateLimit(subject, path string) string {
	return fmt.Sprintf("rate_limit:%s:%s", subject, path)
}
func (keyBuilder) TokenBucket(name, subject string) string {
	return fmt.Sprintf("tb:%s:%s", name, subject)
}
func (keyBuilder) LoginAttemptsEmail(email string) string {
	return "login_attempts:email:" + email
}
func (keyBuilder) LoginAttemptsIP(ip string) string { return "login_attempts:ip:" + ip }
