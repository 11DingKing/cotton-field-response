package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateEmail(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "normal", value: "farmer@example.test", valid: true},
		{name: "trimmed", value: " expert@example.test ", valid: true},
		{name: "subdomain", value: "tech@north.example.test", valid: true},
		{name: "empty", value: "", valid: false},
		{name: "spaces", value: "   ", valid: false},
		{name: "no at", value: "farmer.example.test", valid: false},
		{name: "missing host", value: "farmer@", valid: false},
		{name: "missing local", value: "@example.test", valid: false},
		{name: "too long", value: strings.Repeat("a", 250) + "@x.test", valid: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateEmail(testCase.value)
			if testCase.valid && err != nil {
				t.Fatalf("ValidateEmail() error = %v", err)
			}
			if !testCase.valid && !errors.Is(err, ErrValidation) {
				t.Fatalf("ValidateEmail() error = %v, want validation", err)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "valid", value: "Cotton2026Demo", valid: true},
		{name: "valid symbols", value: "Cotton#2026!", valid: true},
		{name: "too short", value: "Cot1", valid: false},
		{name: "missing uppercase", value: "cotton2026demo", valid: false},
		{name: "missing lowercase", value: "COTTON2026DEMO", valid: false},
		{name: "missing digit", value: "CottonFieldDemo", valid: false},
		{name: "too long", value: "A1" + strings.Repeat("a", 128), valid: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidatePassword(testCase.value)
			if testCase.valid && err != nil {
				t.Fatalf("ValidatePassword() error = %v", err)
			}
			if !testCase.valid && !errors.Is(err, ErrValidation) {
				t.Fatalf("ValidatePassword() error = %v, want validation", err)
			}
		})
	}
}

func TestValidateSymptom(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "chinese description", value: "棉株叶片出现连续黄斑并伴有卷曲", valid: true},
		{name: "trimmed description", value: "   棉株顶端叶片出现明显萎蔫和斑点   ", valid: true},
		{name: "short", value: "有黄斑", valid: false},
		{name: "empty", value: "", valid: false},
		{name: "too long", value: strings.Repeat("棉", 2001), valid: false},
		{name: "maximum", value: strings.Repeat("棉", 2000), valid: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateSymptom(testCase.value)
			if testCase.valid && err != nil {
				t.Fatalf("ValidateSymptom() error = %v", err)
			}
			if !testCase.valid && !errors.Is(err, ErrValidation) {
				t.Fatalf("ValidateSymptom() error = %v", err)
			}
		})
	}
}

func TestValidateSeverity(t *testing.T) {
	t.Parallel()
	for severity := 1; severity <= 5; severity++ {
		if err := ValidateSeverity(severity); err != nil {
			t.Errorf("severity %d rejected: %v", severity, err)
		}
	}
	for _, severity := range []int{-5, -1, 0, 6, 10} {
		if err := ValidateSeverity(severity); !errors.Is(err, ErrValidation) {
			t.Errorf("severity %d error = %v", severity, err)
		}
	}
}

func TestValidateMedia(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)
	valid := Media{ObjectKey: "field/photo.jpg", ContentType: "image/jpeg", Checksum: "abc", CapturedAt: now.Add(-time.Minute)}
	cases := []struct {
		name  string
		items []Media
		valid bool
	}{
		{name: "one jpeg", items: []Media{valid}, valid: true},
		{name: "one png", items: []Media{{ObjectKey: "field/photo.png", ContentType: "image/png", Checksum: "png", CapturedAt: now}}, valid: true},
		{name: "multiple unique", items: []Media{valid, {ObjectKey: "field/other.jpg", ContentType: "image/jpeg", Checksum: "def", CapturedAt: now}}, valid: true},
		{name: "empty", items: nil, valid: false},
		{name: "missing key", items: []Media{{ContentType: "image/jpeg", Checksum: "a", CapturedAt: now}}, valid: false},
		{name: "missing checksum", items: []Media{{ObjectKey: "x", ContentType: "image/jpeg", CapturedAt: now}}, valid: false},
		{name: "wrong content type", items: []Media{{ObjectKey: "x", ContentType: "image/gif", Checksum: "a", CapturedAt: now}}, valid: false},
		{name: "future capture", items: []Media{{ObjectKey: "x", ContentType: "image/jpeg", Checksum: "a", CapturedAt: now.Add(6 * time.Minute)}}, valid: false},
		{name: "duplicate checksum", items: []Media{valid, {ObjectKey: "other", ContentType: "image/png", Checksum: "abc", CapturedAt: now}}, valid: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateMedia(testCase.items, now)
			if testCase.valid && err != nil {
				t.Fatalf("ValidateMedia() error = %v", err)
			}
			if !testCase.valid && !errors.Is(err, ErrValidation) {
				t.Fatalf("ValidateMedia() error = %v, want validation", err)
			}
		})
	}
}

func TestValidateMediaRejectsMoreThanTwelve(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	items := make([]Media, 13)
	for index := range items {
		items[index] = Media{ObjectKey: "photo-" + string(rune('a'+index)), ContentType: "image/jpeg",
			Checksum: "checksum-" + string(rune('a'+index)), CapturedAt: now}
	}
	if err := ValidateMedia(items, now); !errors.Is(err, ErrValidation) {
		t.Fatalf("ValidateMedia() error = %v", err)
	}
}

func TestTypedErrorsPreserveSentinels(t *testing.T) {
	t.Parallel()
	fieldError := &FieldError{Field: "severity", Message: "out of range"}
	if !errors.Is(fieldError, ErrValidation) {
		t.Fatal("FieldError does not unwrap to ErrValidation")
	}
	if fieldError.Error() != "severity: out of range" {
		t.Fatalf("FieldError text = %q", fieldError.Error())
	}
	conflict := &ConflictError{Resource: "assignment", Reason: "slot is occupied"}
	if !errors.Is(conflict, ErrConflict) {
		t.Fatal("ConflictError does not unwrap to ErrConflict")
	}
	if conflict.Error() != "assignment conflict: slot is occupied" {
		t.Fatalf("ConflictError text = %q", conflict.Error())
	}
	notFound := WrapNotFound("incident", "inc-1")
	if !errors.Is(notFound, ErrNotFound) {
		t.Fatal("WrapNotFound does not preserve ErrNotFound")
	}
	if !IsClientError(notFound) || IsClientError(errors.New("disk failed")) {
		t.Fatal("IsClientError classification is incorrect")
	}
}
