package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"echogo/internal/paste"
)

type fakePolisher struct {
	out string
	err error
	got string
}

func (f *fakePolisher) Polish(_ context.Context, raw string) (string, error) {
	f.got = raw
	return f.out, f.err
}

func fixedRecognizer(text string) Recognizer {
	return func(context.Context) (string, error) { return text, nil }
}

func TestProcessPolishesAndPastes(t *testing.T) {
	pl := &fakePolisher{out: "今天试一下 SwiftPM。"}
	var gotText string
	var gotPID int
	p := Processor{
		Polisher: pl, LLMEnabled: true, HasLLMKey: true, MinCharsToPolish: 4,
		Paster: func(text string, pid int, delay time.Duration) (paste.Outcome, error) {
			gotText, gotPID = text, pid
			return paste.Pasted, nil
		},
	}
	res, err := p.Process(context.Background(), fixedRecognizer("  呃那个今天试一下 SwiftPM  "), 42)
	if err != nil {
		t.Fatal(err)
	}
	if pl.got != "呃那个今天试一下 SwiftPM" {
		t.Errorf("polisher got raw %q", pl.got)
	}
	if res.Final != "今天试一下 SwiftPM。" || !res.Polished || gotText != res.Final || gotPID != 42 {
		t.Errorf("result %+v, pasted %q pid %d", res, gotText, gotPID)
	}
	if res.Outcome != paste.Pasted {
		t.Errorf("outcome = %q", res.Outcome)
	}
}

func TestPrePolishRunsBeforeLLMAndFinalizeAfter(t *testing.T) {
	pl := &fakePolisher{out: "LLM 输出"}
	p := Processor{
		Polisher: pl, LLMEnabled: true, HasLLMKey: true, MinCharsToPolish: 1,
		PrePolish: func(s string) string { return strings.ReplaceAll(s, "k8s", "Kubernetes") },
		Finalize:  func(s string) string { return strings.ReplaceAll(s, "LLM", "Final") },
	}
	res, err := p.FinishText(context.Background(), "用 k8s 部署")
	if err != nil {
		t.Fatal(err)
	}
	if pl.got != "用 Kubernetes 部署" {
		t.Errorf("polisher got %q", pl.got)
	}
	if res.Raw != "用 k8s 部署" || res.Final != "Final 输出" {
		t.Errorf("result = %+v", res)
	}
	off := Processor{
		PrePolish: func(s string) string { return strings.ReplaceAll(s, "k8s", "Kubernetes") },
		Finalize:  func(s string) string { return strings.ReplaceAll(s, "Kubernetes", "K8S-FINAL") },
	}
	res, err = off.FinishText(context.Background(), "用 k8s")
	if err != nil {
		t.Fatal(err)
	}
	if res.Final != "用 K8S-FINAL" || res.Raw != "用 k8s" {
		t.Errorf("pre-replace fallback = %+v", res)
	}
}

func TestFinalizeAppliesToPolishedAndFallback(t *testing.T) {
	pl := &fakePolisher{out: "用 k8s 部署"}
	fin := func(s string) string { return strings.ReplaceAll(s, "k8s", "Kubernetes") }
	p := Processor{Polisher: pl, LLMEnabled: true, HasLLMKey: true, MinCharsToPolish: 1, Finalize: fin}
	res, err := p.FinishText(context.Background(), "原文")
	if err != nil {
		t.Fatal(err)
	}
	if res.Final != "用 Kubernetes 部署" || !res.Polished {
		t.Errorf("final = %q polished=%v", res.Final, res.Polished)
	}
	fallback := Processor{Polisher: &fakePolisher{err: errors.New("boom")}, LLMEnabled: true, HasLLMKey: true, MinCharsToPolish: 1, Finalize: fin}
	res, err = fallback.FinishText(context.Background(), "用 k8s")
	if err != nil {
		t.Fatal(err)
	}
	if res.Final != "用 Kubernetes" || res.Warning == "" {
		t.Errorf("fallback = %+v", res)
	}
	called := false
	p2 := Processor{Finalize: fin, Paster: func(text string, _ int, _ time.Duration) (paste.Outcome, error) {
		called = true
		if text != "用 Kubernetes" {
			t.Errorf("pasted = %q", text)
		}
		return paste.Pasted, nil
	}}
	res, err = p2.ProcessText(context.Background(), "用 k8s", 0)
	if err != nil || !called || res.Final != "用 Kubernetes" {
		t.Errorf("ProcessText final=%q called=%v err=%v", res.Final, called, err)
	}
}

func TestProcessSkipsPolishForShortTextOrMissingKey(t *testing.T) {
	pl := &fakePolisher{out: "不应该被调用"}
	var gotText string
	p := Processor{
		Polisher: pl, LLMEnabled: true, HasLLMKey: true, MinCharsToPolish: 4,
		Paster: func(text string, pid int, delay time.Duration) (paste.Outcome, error) {
			gotText = text
			return paste.CopiedNeedsAccessibility, nil
		},
	}
	res, err := p.Process(context.Background(), fixedRecognizer("好的"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if pl.got != "" || res.Polished || gotText != "好的" || res.Outcome != paste.CopiedNeedsAccessibility {
		t.Errorf("short text: result=%+v polisher=%q text=%q", res, pl.got, gotText)
	}
	if res.Warning != "" {
		t.Errorf("short text warning = %q", res.Warning)
	}

	p2 := Processor{
		LLMEnabled: true, HasLLMKey: false, MinCharsToPolish: 4,
		Paster: func(string, int, time.Duration) (paste.Outcome, error) { return paste.Pasted, nil },
	}
	res2, err := p2.Process(context.Background(), fixedRecognizer("这是一段足够长的文字"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res2.Warning, "LLM Key") || res2.Final != "这是一段足够长的文字" {
		t.Errorf("missing key: %+v", res2)
	}
}

func TestProcessFallsBackToRawOnPolishError(t *testing.T) {
	pl := &fakePolisher{err: errors.New("boom")}
	p := Processor{
		Polisher: pl, LLMEnabled: true, HasLLMKey: true, MinCharsToPolish: 4,
		Paster: func(string, int, time.Duration) (paste.Outcome, error) { return paste.Pasted, nil },
	}
	res, err := p.Process(context.Background(), fixedRecognizer("这是一段足够长的文字"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Polished || res.Final != "这是一段足够长的文字" || !strings.Contains(res.Warning, "润色失败") {
		t.Errorf("fallback result = %+v", res)
	}
}

func TestProcessTextSkipsPasteForEmptyFinal(t *testing.T) {
	called := false
	p := Processor{Paster: func(string, int, time.Duration) (paste.Outcome, error) {
		called = true
		return paste.Pasted, nil
	}}
	res, err := p.ProcessText(context.Background(), "   ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if called || res.Final != "" || res.Outcome != "" {
		t.Errorf("empty final pasted: %+v called=%v", res, called)
	}
}

func TestProcessPropagatesErrors(t *testing.T) {
	recErr := errors.New("asr failed")
	p := Processor{}
	if _, err := p.Process(context.Background(), func(context.Context) (string, error) { return "", recErr }, 0); !errors.Is(err, recErr) {
		t.Fatalf("err = %v, want recognize error", err)
	}
	p2 := Processor{
		Paster: func(string, int, time.Duration) (paste.Outcome, error) {
			return "", errors.New("paste failed")
		},
	}
	if _, err := p2.Process(context.Background(), fixedRecognizer("hello there friend"), 0); err == nil {
		t.Fatal("want paste error")
	}
}
