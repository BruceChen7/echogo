package pipeline

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"echogo/internal/paste"
	"echogo/internal/polish"
)

// Paster inserts text at the cursor and returns how it ended.
type Paster func(text string, expectedPID int, restoreDelay time.Duration) (paste.Outcome, error)

// Recognizer returns the raw transcript of the current recording.
type Recognizer func(ctx context.Context) (string, error)

type Processor struct {
	Polisher         polish.Polisher
	Paster           Paster
	PrePolish        func(string) string
	Finalize         func(string) string
	LLMEnabled       bool
	HasLLMKey        bool
	MinCharsToPolish int
	RestoreDelay     time.Duration
}

type Result struct {
	Raw      string
	Final    string
	Polished bool
	Warning  string
	Outcome  paste.Outcome
}

// Process recognizes the recording, optionally polishes it, and inserts it.
func (p Processor) Process(ctx context.Context, recognize Recognizer, frontPID int) (Result, error) {
	raw, err := recognize(ctx)
	if err != nil {
		return Result{}, err
	}
	return p.ProcessText(ctx, raw, frontPID)
}

// FinishText polishes raw text and applies finalize without inserting it.
func (p Processor) FinishText(ctx context.Context, raw string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	raw = strings.TrimSpace(raw)
	prepared := raw
	if p.PrePolish != nil {
		prepared = strings.TrimSpace(p.PrePolish(prepared))
	}
	final := prepared
	res := Result{Raw: raw}
	if p.LLMEnabled {
		if !p.HasLLMKey {
			res.Warning = "未配置 LLM Key，已输出原文"
		} else if utf8.RuneCountInString(prepared) >= p.MinCharsToPolish && p.Polisher != nil {
			out, err := p.Polisher.Polish(ctx, prepared)
			if err != nil {
				res.Warning = "润色失败，已输出原文"
			} else if text := strings.TrimSpace(out); text != "" {
				final = text
				res.Polished = true
			}
		}
	}
	if p.Finalize != nil {
		final = strings.TrimSpace(p.Finalize(final))
	}
	res.Final = final
	return res, nil
}

// ProcessText polishes raw text and inserts it.
func (p Processor) ProcessText(ctx context.Context, raw string, frontPID int) (Result, error) {
	res, err := p.FinishText(ctx, raw)
	if err != nil {
		return res, err
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if p.Paster != nil && strings.TrimSpace(res.Final) != "" {
		outcome, err := p.Paster(res.Final, frontPID, p.RestoreDelay)
		if err != nil {
			return res, err
		}
		res.Outcome = outcome
	}
	return res, nil
}
