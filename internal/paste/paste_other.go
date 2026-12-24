//go:build !darwin || ios

package paste

import (
	"errors"
	"time"
)

type Outcome string

const (
	Pasted                   Outcome = "pasted"
	CopiedNeedsAccessibility Outcome = "copied_needs_accessibility"
	CopiedTargetChanged      Outcome = "copied_target_changed"
)

var errUnsupported = errors.New("paste: only available on macOS")

func AccessibilityTrusted() bool { return false }

func Copy(string) error { return errUnsupported }

func Paste(string, int, time.Duration) (Outcome, error) { return "", errUnsupported }
