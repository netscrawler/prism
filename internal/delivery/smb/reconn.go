package smb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"time"

	"github.com/hirochachacha/go-smb2"
)

// startMonitor запускает фоновое восстановление подключения к SMB.
func (smb *SMB) startMonitor(ctx context.Context) {
	smb.log.Info("start smb monitor")

	go func() {
		log := smb.log.With(slog.Any("module", "samba_sender_monitor"))

		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				log.Info(
					"SMB monitor stopped",
					slog.String("reason", ctx.Err().Error()),
				)

				return

			case <-ticker.C:
				if err := smb.check(); err != nil {
					log.Warn(
						"SMB check failed, starting reconnect",
						slog.Any("error", err),
					)
					smb.reconnectLoop(ctx)
				}
			}
		}
	}()
}

// connect открывает подключение и монтирует сетевую папку.
func (smb *SMB) connect(ctx context.Context) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", smb.cfg.Address)
	if err != nil {
		return fmt.Errorf("dial error: %w", err)
	}

	d := &smb2.Dialer{
		Initiator: &smb2.NTLMInitiator{
			User:     smb.cfg.User,
			Password: smb.cfg.Password.Value(),
			Domain:   smb.cfg.Domain,
		},
	}

	sess, err := d.Dial(conn)
	if err != nil {
		closeErr := conn.Close()
		if closeErr != nil {
			smb.log.Error(
				"unable to close connection correctly",
				slog.Any("error", closeErr),
			)
		}

		return fmt.Errorf("smb session error: %w", err)
	}

	fs, err := sess.Mount(smb.cfg.Share)
	if err != nil {
		logoffErr := sess.Logoff()
		if logoffErr != nil {
			smb.log.Error(
				"unable to logoff correctly",
				slog.Any("error", logoffErr),
			)
		}

		closeErr := conn.Close()
		if closeErr != nil {
			smb.log.Error(
				"unable to close connection correctly",
				slog.Any("error", closeErr),
			)
		}

		return fmt.Errorf("mount error: %w", err)
	}

	smb.mu.Lock()

	smb.conn = conn
	smb.session = sess
	smb.fs = mountedShare{fs}
	smb.mu.Unlock()

	slog.Info("SMB connected", slog.String("share", smb.cfg.Share))

	return nil
}

// reconnectLoop восстанавливает SMB-подключение после потери связи.
func (smb *SMB) reconnectLoop(ctx context.Context) {
	log := smb.log.WithGroup("monitor")

	// Паузы ниже ограничивают экспоненциальное ожидание переподключения.
	const (
		// initialDelay задаёт первую паузу после сбоя подключения.
		initialDelay = time.Second
		// maxDelay ограничивает максимальную паузу между попытками.
		maxDelay = time.Minute
	)

	log.Debug("start reconnect loop")

	delay := initialDelay

	for {
		select {
		case <-ctx.Done():
			log.Info(
				"SMB reconnect loop stopped",
				slog.String("reason", ctx.Err().Error()),
			)

			return

		default:
			smb.cleanup()

			err := smb.connect(ctx)
			if err == nil {
				log.Info("SMB reconnected successfully")

				return
			}

			log.Warn("Reconnect attempt failed", slog.Any("error", err))

			//nolint:gosec // jitter для ретраев, не криптография
			sleep := delay/2 + time.Duration(rand.Int64N(int64(delay/2)))
			log.Info("Waiting before next retry", slog.Duration("delay", sleep))

			select {
			case <-ctx.Done():
				return
			case <-time.After(sleep):
			}

			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
		}
	}
}

// check пробует шару; RLock отпускается до переподключения (cleanup берёт Lock).
func (smb *SMB) check() error {
	smb.mu.RLock()
	defer smb.mu.RUnlock()

	if smb.fs == nil {
		return errors.New("smb not connected")
	}

	_, err := smb.fs.Stat(".")

	return err
}

// cleanup закрывает текущую сетевую папку, сессию и соединение.
func (smb *SMB) cleanup() {
	smb.log.Info("start closing connection")

	smb.mu.Lock()
	defer smb.mu.Unlock()

	if smb.fs != nil {
		err := smb.fs.Umount()
		if err != nil {
			smb.log.Error("error unmount share", slog.Any("error", err))
		}

		smb.fs = nil
	}

	if smb.session != nil {
		err := smb.session.Logoff()
		if err != nil {
			smb.log.Error("error logoff session", slog.Any("error", err))
		}

		smb.session = nil
	}

	if smb.conn != nil {
		err := smb.conn.Close()
		if err != nil {
			smb.log.Error("failed close connection", slog.Any("error", err))
		}

		smb.conn = nil
	}

	smb.log.Info("smb connection closed")
}
