package otp

import (
	"backend-toko-buku/internal/services/cache"
	"backend-toko-buku/internal/services/email"
	AppErrorpkg "backend-toko-buku/internal/services/errors"
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
)

type otpServiceImpl struct {
	cache        cache.Cache
	emailService email.Sender
}
type OTPService interface {
	SendOTP(ctx context.Context, email string, purpose string) error
	VerifyOTP(ctx context.Context, email string, otp string, purpose string) error
	ResendOTP(ctx context.Context, email string, purpose string) error
	GetOtpTTL(ctx context.Context, email string, purpose string) (int64, error)
}

func NewOTPService(cache cache.Cache, emailService email.Sender) OTPService {
	return &otpServiceImpl{
		cache:        cache,
		emailService: emailService,
	}
}
func (s *otpServiceImpl) generateOTP() string {
	return fmt.Sprintf("%06d", rand.Intn(1000000))
}
func buildOTPEmailBody(otp string) string {
	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="UTF-8">
</head>
<body style="margin:0;padding:0;background:#f4f4f4;font-family:Arial,sans-serif;">
	<table width="100%%" cellpadding="0" cellspacing="0" style="background:#f4f4f4;padding:30px 0;">
		<tr>
			<td align="center">
				<table width="500" cellpadding="0" cellspacing="0" style="background:#ffffff;border-radius:10px;padding:40px;box-shadow:0 2px 8px rgba(0,0,0,.08);">
					<tr>
						<td align="center">
							<h2 style="margin:0;color:#2563eb;">Diabetes Care</h2>
							<p style="color:#666;margin-top:8px;">Sistem Deteksi Dini Diabetes</p>
						</td>
					</tr>
					<tr>
						<td>
							<p>Halo,</p>
							<p>Terima kasih telah melakukan proses verifikasi akun. Silakan gunakan kode OTP berikut:</p>
							<div style="text-align:center;margin:30px 0;">
								<span style="display:inline-block;padding:16px 32px;font-size:32px;font-weight:bold;letter-spacing:8px;background:#2563eb;color:#ffffff;border-radius:8px;">%s</span>
							</div>
							<p>Kode OTP ini hanya berlaku selama <strong>1 menit</strong>.</p>
							<p>Jangan membagikan kode ini kepada siapa pun, termasuk pihak yang mengatasnamakan Diabetes Care.</p>
							<p>Apabila Anda tidak merasa melakukan permintaan ini, silakan abaikan email ini.</p>
							<hr style="margin:30px 0;border:none;border-top:1px solid #e5e5e5;">
							<p style="font-size:12px;color:#888;text-align:center;">
								Email ini dikirim secara otomatis oleh sistem Diabetes Care.<br>
								Mohon untuk tidak membalas email ini.
							</p>
						</td>
					</tr>
				</table>
			</td>
		</tr>
	</table>
</body>
</html>`, otp)
}

func (s *otpServiceImpl) SendOTP(ctx context.Context, email string, purpose string) error {
	if email == "" || purpose == "" {
		return &AppErrorpkg.AppError{
			Message: "invalid otp parameters",
			Code:    "INVALID_OTP_PARAMS",
			Status:  400,
		}
	}

	otp := s.generateOTP()
	key := fmt.Sprintf("otp:%s:%s", purpose, email)

	if err := s.cache.Set(ctx, key, otp, 1*time.Minute); err != nil {
		return &AppErrorpkg.AppError{
			Message: "failed store otp",
			Code:    "OTP_STORE_FAILED",
			Status:  500,
		}
	}

	body := buildOTPEmailBody(otp)

	if err := s.emailService.Send(ctx, email, "Kode OTP Diabetes Care", body); err != nil {
		if delErr := s.cache.Del(ctx, key); delErr != nil {
			log.Printf("[OTPService][SendOTP] failed cleanup otp key=%s | err=%v", key, delErr)
		}
		return &AppErrorpkg.AppError{
			Message: "failed send email",
			Code:    "EMAIL_FAILED",
			Status:  500,
		}
	}

	return nil
}
func (s *otpServiceImpl) VerifyOTP(ctx context.Context, email, otp, purpose string) error {
	key := fmt.Sprintf("otp:%s:%s", purpose, email)

	stored, err := s.cache.Get(ctx, key)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return &AppErrorpkg.AppError{
				Message: "otp not found or expired",
				Code:    "OTP_NOT_FOUND",
				Status:  http.StatusNotFound,
			}
		}
		return fmt.Errorf("get otp cache failed: %w", err)
	}

	if stored != otp {
		return &AppErrorpkg.AppError{
			Message: "invalid otp",
			Code:    "INVALID_OTP",
			Status:  http.StatusBadRequest, // atau http.StatusUnprocessableEntity jika selaras dengan standar proyek
		}
	}

	if err := s.cache.Del(ctx, key); err != nil {
		log.Printf("[OtpService][VerifyOTP] delete otp key failed | key=%s | err=%v", key, err)
	}

	return nil
}
func (s *otpServiceImpl) GetOtpTTL(ctx context.Context, email string, purpose string) (int64, error) {
	key := fmt.Sprintf("otp:%s:%s", purpose, email)

	ttl, err := s.cache.TTL(ctx, key)
	if err != nil {
		return 0, err
	}

	switch ttl {
	case -2:
		return 0, &AppErrorpkg.AppError{
			Message: "otp not found or expired",
			Code:    "OTP_NOT_FOUND",
			Status:  http.StatusNotFound,
		}
	case -1:
		return 0, &AppErrorpkg.AppError{
			Message: "otp has no expiry",
			Code:    "OTP_NO_EXPIRY",
			Status:  http.StatusBadRequest,
		}
	default:
		if ttl <= 0 {
			return 0, &AppErrorpkg.AppError{
				Message: "otp not found or expired",
				Code:    "OTP_NOT_FOUND",
				Status:  http.StatusNotFound,
			}
		}

		return int64(ttl.Seconds()), nil
	}
}
func (s *otpServiceImpl) ResendOTP(ctx context.Context, email string, purpose string) error {

	key := fmt.Sprintf("otp:%s:%s", purpose, email)

	ttl, err := s.cache.TTL(ctx, key)
	if err != nil {
		return err
	}

	if ttl > 0 {
		return &AppErrorpkg.AppError{
			Message: fmt.Sprintf("wait %d seconds before requesting again", int(ttl.Seconds())),
			Code:    "WAIT_COOLDOWN",
			Status:  429,
		}
	}

	if err := s.SendOTP(ctx, email, purpose); err != nil {
		return &AppErrorpkg.AppError{
			Message: "failed to send OTP",
			Code:    "OTP_SEND_FAILED",
			Status:  500,
		}
	}

	return nil
}
