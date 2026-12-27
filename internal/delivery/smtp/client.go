package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"prism/internal/delivery/guard"
	"prism/internal/delivery/outcome"
	"prism/internal/pkg/retry"
)

// Sender отправляет письма через настроенный SMTP-сервер.
type Sender struct {
	// cfg содержит настройки сервиса.
	cfg Config
	// delays задаёт паузы между повторными попытками.
	delays retry.Delays
	// log записывает события и ошибки доставки.
	log *slog.Logger
}

// New создаёт SMTP-отправитель с повторами временных ошибок.
func New(cfg Config, delays retry.Delays, log *slog.Logger) *Sender {
	l := log.With(slog.Any("module", "smtp_sender"))

	return &Sender{
		cfg:    cfg,
		delays: delays,
		log:    l,
	}
}

// Check проверяет TLS и авторизацию без отправки письма.
func Check(ctx context.Context, cfg Config) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	return New(cfg, nil, slog.New(slog.DiscardHandler)).send(ctx, nil, nil)
}

// Send отправляет письмо через SMTP с повторами временных ошибок.
func (s *Sender) Send(ctx context.Context, mail Mail) error {
	if s.cfg.Host == "" {
		return errors.New("SMTP disabled")
	}

	if strings.ContainsAny(mail.MessageID, "<>\r\n \t") {
		return errors.New("invalid SMTP message ID")
	}

	message := s.buildMessage(mail)

	recipients := slices.Concat(mail.Recipients, mail.Copy)
	if len(recipients) == 0 {
		return errors.New("no recipients specified")
	}

	return retry.Do(
		ctx,
		s.delays,
		s.log,
		"smtp.Send",
		func(ctx context.Context) error {
			return guard.Attempt(ctx, true, func(ctx context.Context) error {
				return classify(s.send(ctx, message, recipients))
			})
		},
	)
}

// send выполняет одну попытку SMTP-доставки письма.
func (s *Sender) send(
	ctx context.Context,
	message []byte,
	recipients []string,
) error {
	addr := net.JoinHostPort(s.cfg.Host, s.cfg.Port)

	tlsConfig := &tls.Config{
		ServerName: s.cfg.Host,
	}

	conn, err := (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	if err != nil {
		s.log.ErrorContext(
			ctx,
			"failed to connect to SMTP server",
			slog.Any("error", err),
		)

		return fmt.Errorf("connect to SMTP: %w", err)
	}

	defer conn.Close()

	return s.sendConn(ctx, conn, message, recipients)
}

func (s *Sender) sendConn(
	ctx context.Context,
	conn net.Conn,
	message []byte,
	recipients []string,
) error {
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close() //nolint:gosec // Отмена не требует повторного закрытия.
	})
	defer stop()

	auth := smtp.PlainAuth("", s.cfg.Email, s.cfg.Password.Value(), s.cfg.Host)

	if deadline, ok := ctx.Deadline(); ok {
		if deadlineErr := conn.SetDeadline(deadline); deadlineErr != nil {
			return fmt.Errorf("set SMTP deadline: %w", deadlineErr)
		}
	}

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		s.log.ErrorContext(
			ctx,
			"failed to create SMTP client",
			slog.Any("error", err),
		)

		return fmt.Errorf("create SMTP client: %w", err)
	}

	if err = client.Auth(auth); err != nil {
		s.log.ErrorContext(
			ctx,
			"failed to authenticate",
			slog.Any("error", err),
		)

		return fmt.Errorf("authenticate: %w", err)
	}

	if message == nil {
		return client.Quit()
	}

	if err = client.Mail(s.cfg.Email); err != nil {
		s.log.ErrorContext(ctx, "failed to set sender", slog.Any("error", err))

		return fmt.Errorf("set sender: %w", err)
	}

	for _, recipient := range recipients {
		err = client.Rcpt(recipient)
		if err != nil {
			s.log.ErrorContext(
				ctx,
				"failed to add recipient",
				slog.String("recipient", recipient),
				slog.Any("error", err),
			)

			return fmt.Errorf("add recipient %s: %w", recipient, err)
		}
	}

	if checkErr := guard.Check(ctx); checkErr != nil {
		return retry.Permanent(checkErr)
	}

	w, err := client.Data()
	if err != nil {
		s.log.ErrorContext(
			ctx,
			"failed to get data writer",
			slog.Any("error", err),
		)

		return fmt.Errorf("get data writer: %w", err)
	}

	if _, err = w.Write(message); err != nil {
		s.log.ErrorContext(
			ctx,
			"failed to write message",
			slog.Any("error", err),
		)

		return retry.Permanent(
			outcome.MarkUnknown(fmt.Errorf("write message: %w", err)),
		)
	}

	if err = w.Close(); err != nil {
		s.log.ErrorContext(
			ctx,
			"failed to close writer",
			slog.Any("error", err),
		)

		if reply, ok := errors.AsType[*textproto.Error](
			err,
		); ok && reply.Code >= 400 &&
			reply.Code < 600 {
			return retry.Permanent(err)
		}

		return retry.Permanent(
			outcome.MarkUnknown(fmt.Errorf("close writer: %w", err)),
		)
	}

	s.log.InfoContext(
		ctx,
		"email sent successfully",
		slog.Int("recipients", len(recipients)),
	)

	return nil
}

// buildMessage собирает MIME-сообщение из текста и вложений.
func (s *Sender) buildMessage(mail Mail) []byte {
	var buf bytes.Buffer

	fmt.Fprintf(&buf, "From: %s <%s>\r\n", s.cfg.Email, s.cfg.Email)

	fmt.Fprintf(&buf, "To: %s\r\n", strings.Join(mail.Recipients, ", "))

	if len(mail.Copy) > 0 {
		fmt.Fprintf(&buf, "Cc: %s\r\n", strings.Join(mail.Copy, ", "))
	}

	encodedSubject := mime.QEncoding.Encode("utf-8", mail.Subject)
	fmt.Fprintf(&buf, "Subject: %s\r\n", encodedSubject)

	fmt.Fprintf(&buf, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))

	messageID := mail.MessageID
	if messageID == "" {
		messageID = fmt.Sprintf(
			"%d.%s@%s",
			time.Now().UnixNano(),
			randomBoundary(),
			s.cfg.Host,
		)
	}

	fmt.Fprintf(&buf, "Message-ID: <%s>\r\n", messageID)
	buf.WriteString("MIME-Version: 1.0\r\n")

	boundary := "boundary-" + randomBoundary()

	if len(mail.Attachments) > 0 {
		fmt.Fprintf(
			&buf,
			"Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n",
			boundary,
		)

		fmt.Fprintf(&buf, "--%s\r\n", boundary)
		writeBody(&buf, mail.Body)
		buf.WriteString("\r\n")

		for _, f := range mail.Attachments {
			file, name := f.File, f.Name
			s.writeAttachment(&buf, boundary, file, name)
		}

		fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	} else {
		writeBody(&buf, mail.Body)
	}

	return buf.Bytes()
}

func writeBody(buf *bytes.Buffer, body string) {
	buf.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	buf.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")

	encoded := quotedprintable.NewWriter(buf)
	//nolint:errcheck,gosec // bytes.Buffer не возвращает ошибок записи.
	_, _ = io.WriteString(encoded, body)
	_ = encoded.Close() //nolint:gosec // Сброс в bytes.Buffer не возвращает ошибок.

	buf.WriteString("\r\n")
}

// writeAttachment кодирует и добавляет файл во вложения MIME-сообщения.
func (s *Sender) writeAttachment(
	buf *bytes.Buffer,
	boundary string,
	file *bytes.Buffer,
	name string,
) {
	fmt.Fprintf(buf, "--%s\r\n", boundary)

	ext := filepath.Ext(name)

	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	fmt.Fprintf(buf, "Content-Type: %s; name=\"%s\"\r\n", mimeType, name)
	buf.WriteString("Content-Transfer-Encoding: base64\r\n")
	fmt.Fprintf(
		buf,
		"Content-Disposition: attachment; filename=\"%s\"\r\n\r\n",
		name,
	)

	encoded := base64.StdEncoding.EncodeToString(file.Bytes())

	// maxLineLen ограничивает длину строки Base64 во вложении MIME.
	const maxLineLen = 76

	totalLen := len(encoded)

	for i := 0; i < totalLen; i += maxLineLen {
		end := min(i+maxLineLen, totalLen)
		buf.WriteString(encoded[i:end])
		buf.WriteString("\r\n")
	}

	buf.WriteString("\r\n")
}

// randomBoundary создаёт границу MIME-частей для письма.
func randomBoundary() string {
	return rand.Text()
}
