package auth

import (
	"backend-toko-buku/internal/dto"
	"backend-toko-buku/internal/models"
	"backend-toko-buku/internal/repository"
	"backend-toko-buku/internal/services/cache"
	AppErrorpkg "backend-toko-buku/internal/services/errors"
	"backend-toko-buku/internal/services/hash"
	"backend-toko-buku/internal/services/otp"
	"backend-toko-buku/internal/utils"
	"backend-toko-buku/internal/utils/mappers"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type RegisterService struct {
	userRepo repository.UserRepository
	hasher   hash.PasswordHasher
	cache    cache.Cache
	otp      otp.OTPService
}

func NewRegisterService(
	userRepo repository.UserRepository,
	hasher hash.PasswordHasher,
	cache cache.Cache,
	otp otp.OTPService,
) *RegisterService {
	return &RegisterService{
		userRepo: userRepo,
		hasher:   hasher,
		cache:    cache,
		otp:      otp,
	}
}

func (s *RegisterService) RegisterUser(ctx context.Context, req dto.UserCreateRequest) (dto.UserCreteResponse, error) {
	errorMap, err := s.Validation(req)
	if err != nil {
		return dto.UserCreteResponse{}, fmt.Errorf("validate user failed: %w", err)
	}
	if len(errorMap) > 0 {
		return dto.UserCreteResponse{}, &AppErrorpkg.AppError{
			Message: "Validation error",
			Code:    "VALIDATION_ERROR",
			Status:  422,
			Errors:  errorMap,
		}
	}

	emailKey := "register:" + req.Email
	existingToken, err := s.cache.Get(ctx, emailKey)
	if err != nil && !errors.Is(err, redis.Nil) {
		return dto.UserCreteResponse{}, fmt.Errorf("get email key failed: %w", err)
	}
	cooldownKey := "otp_cooldown:register:" + req.Email
	if existingToken != "" {

		exists, err := s.cache.Get(ctx, cooldownKey)
		if err != nil && !errors.Is(err, redis.Nil) {
			return dto.UserCreteResponse{}, fmt.Errorf("get otp cooldown key failed: %w", err)
		}
		if exists != "" {
			return dto.UserCreteResponse{}, &AppErrorpkg.AppError{
				Message: "Email is currently being verified. Please wait a moment before trying again.",
				Code:    "OTP_COOLDOWN",
				Status:  http.StatusTooManyRequests,
			}
		}

		if err := s.cache.Del(ctx, "register:"+existingToken); err != nil {
			log.Printf("[RegisterService] delete pending register failed: %v", err)
		}

		if err := s.cache.Del(ctx, "otp:register:"+req.Email); err != nil {
			log.Printf("[RegisterService] delete register otp failed: %v", err)
		}
	}
	hashedPassword, err := s.hasher.Hash(req.Password)
	if err != nil {
		return dto.UserCreteResponse{}, fmt.Errorf("hashed password failed: %w", err)
	}
	token := uuid.NewString()

	pendingKey := "register:" + token

	user := dto.PendingUser{
		Name:     req.Name,
		Username: req.Username,
		Email:    req.Email,
		Password: hashedPassword,
	}

	userData, err := json.Marshal(user)
	if err != nil {
		return dto.UserCreteResponse{}, fmt.Errorf("marshal pending user failed: %w", err)
	}

	if err := s.cache.Set(ctx, pendingKey, userData, 15*time.Minute); err != nil {
		return dto.UserCreteResponse{}, fmt.Errorf("set user pendingKey failed: %w", err)
	}

	if err := s.cache.Set(ctx, emailKey, token, 15*time.Minute); err != nil {
		return dto.UserCreteResponse{}, fmt.Errorf("set user emailKey failed: %w", err)
	}

	if err := s.cache.Set(ctx, cooldownKey, "1", 3*time.Minute); err != nil {
		return dto.UserCreteResponse{}, fmt.Errorf("set user cooldownKey failed: %w", err)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		if err := s.otp.SendOTP(ctx, req.Email, "register"); err != nil {
			log.Printf("[RegisterService][Create_User] send otp failed | err=%v", err)
		}
	}()
	return dto.UserCreteResponse{
		Token:    token,
		Email:    req.Email,
		Username: req.Username,
	}, nil
}
func (s *RegisterService) Verification(ctx context.Context, req dto.UserVerifRegisterRequest) (dto.UserResponse, error) {
	pendingKey := fmt.Sprintf("register:%s", req.Token)

	val, err := s.cache.Get(ctx, pendingKey)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return dto.UserResponse{}, &AppErrorpkg.AppError{
				Message: "Token not found",
				Code:    "TOKEN_NOT_FOUND",
				Status:  http.StatusNotFound,
			}
		}
		return dto.UserResponse{}, fmt.Errorf("get pending register key failed: %w", err)
	}

	var pendingUser dto.PendingUser
	if err := json.Unmarshal([]byte(val), &pendingUser); err != nil {
		return dto.UserResponse{}, fmt.Errorf("unmarshal pending user failed: %w", err)
	}
	if err := s.otp.VerifyOTP(ctx, pendingUser.Email, req.Otp, "register"); err != nil {
		return dto.UserResponse{}, err
	}
	user := models.User{
		Name:     pendingUser.Name,
		Username: pendingUser.Username,
		Email:    pendingUser.Email,
		Password: pendingUser.Password,
	}

	emailKey := "register:" + pendingUser.Email
	cooldownKey := "otp_cooldown:register:" + pendingUser.Email

	if err := s.userRepo.Create(&user); err != nil {
		if utils.IsDuplicateError(err) {
			_ = s.cache.Del(ctx, pendingKey)
			_ = s.cache.Del(ctx, emailKey)
			return dto.UserResponse{}, &AppErrorpkg.AppError{
				Message: "username or email already exists",
				Code:    "DUPLICATE_USER",
				Status:  http.StatusConflict,
			}
		}

		return dto.UserResponse{}, fmt.Errorf("create user failed: %w", err)
	}

	go func(pKey, eKey, cKey string) {
		delCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := s.cache.Del(delCtx, pKey); err != nil {
			log.Printf("[RegisterService] delete pending key failed | key=%s | err=%v", pKey, err)
		}
		if err := s.cache.Del(delCtx, eKey); err != nil {
			log.Printf("[RegisterService] delete register email key failed | key=%s | err=%v", eKey, err)
		}
		if err := s.cache.Del(delCtx, cKey); err != nil {
			log.Printf("[RegisterService] delete otp cooldown key failed | key=%s | err=%v", cKey, err)
		}
	}(pendingKey, emailKey, cooldownKey)

	return mappers.ToUserResponseDetail(user), nil
}

func (s *RegisterService) GetTTL(ctx context.Context, req dto.ResendOTPRequest) (dto.GetOtpTTLResponse, error) {
	pendingKey := fmt.Sprintf("register:%s", req.Token)

	val, err := s.cache.Get(ctx, pendingKey)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return dto.GetOtpTTLResponse{}, &AppErrorpkg.AppError{
				Message: "Token not found",
				Code:    "TOKEN_NOT_FOUND",
				Status:  http.StatusNotFound,
			}
		}

		return dto.GetOtpTTLResponse{}, fmt.Errorf("get pending register failed: %w", err)
	}

	var user dto.PendingUser
	if err := json.Unmarshal([]byte(val), &user); err != nil {
		return dto.GetOtpTTLResponse{}, fmt.Errorf("unmarshal pending user failed: %w", err)
	}

	ttl, err := s.otp.GetOtpTTL(ctx, user.Email, "register")
	if err != nil {
		return dto.GetOtpTTLResponse{}, fmt.Errorf("get otp ttl failed: %w", err)
	}

	return dto.GetOtpTTLResponse{
		OtpTTL: ttl,
	}, nil
}

func (s *RegisterService) Validation(req dto.UserCreateRequest) (map[string]string, error) {
	errorMap := make(map[string]string)

	EmailExist, err := s.userRepo.IsEmailExists(req.Email)
	if err != nil {
		return nil, fmt.Errorf("find user by email failed: %w", err)
	}
	UsernameExist, err := s.userRepo.IsUsernameExists(req.Username)
	if err != nil {
		return nil, fmt.Errorf("find user by username failed: %w", err)
	}
	if EmailExist {
		errorMap["email"] = "email already exists"
	}
	if UsernameExist {
		errorMap["username"] = "username already exists"
	}
	return errorMap, nil
}
