package dto

type UserResponse struct {
	Id        uint   `json:"id"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Image     string `json:"image"`
	Role      int    `json:"role"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type UserCreateRequest struct {
	Name     string `json:"name" binding:"required"`
	Username string `json:"username" binding:"required" gorm:"unique;not null"`
	Email    string `json:"email" binding:"required" gorm:"unique;not null"`
	Password string `json:"password" binding:"required"`
}
type UserCreteResponse struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Token    string `json:"token"`
}
type PendingUser struct {
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}
type UserVerifRegisterRequest struct {
	Token string `json:"token"`
	Otp   string `json:"otp" binding:"required,len=6,numeric"`
}
type UserResendOtpRequest struct {
	Id int `json:"id" binding:"required"`
}
type GetOtpTTLResponse struct {
	OtpTTL int64 `json:"otp_ttl"`
}
type ResendOTPRequest struct {
	Token string `json:"token"`
}
