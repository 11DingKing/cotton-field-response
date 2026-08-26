package domain

import (
	"net/mail"
	"strings"
	"time"
)

func ValidateEmail(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return &FieldError{Field: "email", Message: "is required"}
	}
	if len(value) > 254 {
		return &FieldError{Field: "email", Message: "is too long"}
	}
	if _, err := mail.ParseAddress(value); err != nil {
		return &FieldError{Field: "email", Message: "is invalid"}
	}
	return nil
}

func ValidatePassword(value string) error {
	if len(value) < 10 {
		return &FieldError{Field: "password", Message: "must contain at least 10 characters"}
	}
	if len(value) > 128 {
		return &FieldError{Field: "password", Message: "is too long"}
	}
	var upper, lower, digit bool
	for _, r := range value {
		switch {
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= '0' && r <= '9':
			digit = true
		}
	}
	if !upper || !lower || !digit {
		return &FieldError{Field: "password", Message: "must contain upper, lower and digit characters"}
	}
	return nil
}

func ValidateSymptom(value string) error {
	value = strings.TrimSpace(value)
	if len([]rune(value)) < 10 {
		return &FieldError{Field: "symptom", Message: "must contain at least 10 characters"}
	}
	if len([]rune(value)) > 2000 {
		return &FieldError{Field: "symptom", Message: "must not exceed 2000 characters"}
	}
	return nil
}

func ValidateSeverity(value int) error {
	if value < 1 || value > 5 {
		return &FieldError{Field: "severity", Message: "must be between 1 and 5"}
	}
	return nil
}

func ValidateMedia(items []Media, submittedAt time.Time) error {
	if len(items) == 0 {
		return &FieldError{Field: "media", Message: "at least one field photo is required"}
	}
	if len(items) > 12 {
		return &FieldError{Field: "media", Message: "must not exceed 12 items"}
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.ObjectKey == "" || item.Checksum == "" {
			return &FieldError{Field: "media", Message: "object key and checksum are required"}
		}
		if item.ContentType != "image/jpeg" && item.ContentType != "image/png" {
			return &FieldError{Field: "media", Message: "only JPEG and PNG are accepted"}
		}
		if item.CapturedAt.After(submittedAt.Add(5 * time.Minute)) {
			return &FieldError{Field: "media", Message: "capture time cannot be in the future"}
		}
		if _, ok := seen[item.Checksum]; ok {
			return &FieldError{Field: "media", Message: "duplicate checksum"}
		}
		seen[item.Checksum] = struct{}{}
	}
	return nil
}
