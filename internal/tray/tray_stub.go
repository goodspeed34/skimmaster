//go:build !windows

package tray

import (
	"context"
	"errors"
)

func Start(context.Context, string, func() string, context.CancelFunc) error {
	return errors.New("--tray requires Windows")
}
