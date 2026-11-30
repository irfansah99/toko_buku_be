package email

import (
	"context"

	"gopkg.in/gomail.v2"
)

type EmailService struct {
	Host     string
	Port     int
	Email    string
	Password string
}
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

func NewEmailService(host string, port int, email, password string) *EmailService {
	return &EmailService{
		Host:     host,
		Port:     port,
		Email:    email,
		Password: password,
	}
}

func (e *EmailService) Send(ctx context.Context, to, subject, body string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	m := gomail.NewMessage()
	m.SetAddressHeader("From", e.Email, "Diabetes Care")
	m.SetHeader("To", to)
	m.SetHeader("Subject", subject)
	m.SetBody("text/html", body)

	d := gomail.NewDialer(e.Host, e.Port, e.Email, e.Password)

	errCh := make(chan error, 1)
	go func() {
		errCh <- d.DialAndSend(m)
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}
