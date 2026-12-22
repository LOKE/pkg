package validation

import (
	"context"
	"strings"
	"testing"

	"github.com/LOKE/pkg/errors"
	"github.com/go-playground/validator/v10"
	"github.com/shopspring/decimal"
)

type testReq struct {
	OrganizationUID string `json:"organizationUid" validate:"required,min=1"`
}

type testRes struct {
	OK bool
}

func TestWithValidator_RejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	validatorMiddleware, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}

	called := false
	method := WithValidator(validatorMiddleware, func(ctx context.Context, req testReq) (testRes, error) {
		called = true
		return testRes{OK: true}, nil
	})

	got, err := method(context.Background(), testReq{OrganizationUID: ""})
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	if !strings.Contains(err.Error(), "organizationUid") {
		t.Fatalf("expected error to reference json field name, got: %v", err)
	}
	if got != (testRes{}) {
		t.Fatalf("expected zero-value response, got %+v", got)
	}
	if called {
		t.Fatal("expected wrapped method not to be called on validation failure")
	}
}

func TestWithValidator_AllowsValidRequest(t *testing.T) {
	t.Parallel()

	validatorMiddleware, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}

	called := false
	method := WithValidator(validatorMiddleware, func(ctx context.Context, req testReq) (testRes, error) {
		called = true
		return testRes{OK: true}, nil
	})

	got, err := method(context.Background(), testReq{OrganizationUID: "org-1"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !called {
		t.Fatal("expected wrapped method to be called")
	}
	if got != (testRes{OK: true}) {
		t.Fatalf("unexpected response: %+v", got)
	}
}

type missingJSONTagReq struct {
	OrganizationUID string `validate:"required,min=1"`
}

func TestWithValidator_ValidationErrorFallsBackToFieldNameWhenJSONTagMissing(t *testing.T) {
	t.Parallel()

	validatorMiddleware, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}

	method := WithValidator(validatorMiddleware, func(ctx context.Context, req missingJSONTagReq) (testRes, error) {
		return testRes{OK: true}, nil
	})

	_, err = method(context.Background(), missingJSONTagReq{OrganizationUID: ""})
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	if !strings.Contains(err.Error(), "OrganizationUID") {
		t.Fatalf("expected error to reference struct field name, got: %v", err)
	}
}

func newTestValidator(t *testing.T) *Validator {
	t.Helper()

	v, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}
	return v
}

func assertInvalid[Req any](t *testing.T, v *Validator, req Req, want string) {
	t.Helper()

	method := WithVoidValidator(v, func(ctx context.Context, req Req) error {
		t.Error("expected wrapped method not to be called on validation failure")
		return nil
	})

	err := method(context.Background(), req)
	if err == nil || err.Error() != want {
		t.Fatalf("expected error %q, got %v", want, err)
	}
	if !errors.IsPublic(err) || errors.ErrorCode(err) != "invalid_argument" {
		t.Fatalf("expected public invalid_argument error, got %#v", err)
	}
}

func TestValidationError_ExposesFailedFields(t *testing.T) {
	t.Parallel()

	type req struct {
		To string `json:"to" validate:"email"`
	}

	method := WithVoidValidator(newTestValidator(t), func(context.Context, req) error { return nil })

	verrs, ok := errors.AsType[validator.ValidationErrors](method(context.Background(), req{To: "not-an-email"}))
	if !ok || len(verrs) != 1 {
		t.Fatalf("expected one wrapped validation error, got %v", verrs)
	}
	if verrs[0].Field() != "to" || verrs[0].Tag() != "email" {
		t.Fatalf("expected to/email to fail, got %s/%s", verrs[0].Field(), verrs[0].Tag())
	}
}

func TestValidationError_ExtraTranslations(t *testing.T) {
	t.Parallel()

	type req struct {
		Link     string `json:"link" validate:"http_url"`
		Country  string `json:"country" validate:"iso3166_1_alpha2"`
		Timezone string `json:"timezone" validate:"timezone"`
		ID       string `json:"id" validate:"uuid_rfc4122"`
	}

	assertInvalid(t, newTestValidator(t), req{"x", "x", "x", "x"},
		"link must be a valid URL, country must be a valid two-letter country code, "+
			"timezone must be a valid time zone, id must be a valid UUID")
}

func TestValidationError_UntranslatedTag(t *testing.T) {
	t.Parallel()

	v := newTestValidator(t)
	v.RegisterStructValidation(func(sl validator.StructLevel) {
		sl.ReportError("", "other", "Other", "untranslated", "")
	}, testReq{})

	assertInvalid(t, v, testReq{}, "organizationUid is a required field, other is invalid")
}

func TestValidationError_FieldNamesAndNestedStructs(t *testing.T) {
	t.Parallel()

	type req struct {
		WithOptions string  `json:"withOptions,omitempty" validate:"required"`
		Hidden      string  `json:"-" validate:"required"`
		Nested      testReq `json:"nested" validate:"required"`
	}

	assertInvalid(t, newTestValidator(t), req{},
		"withOptions is a required field, Hidden is a required field, nested is a required field")
}

func TestValidationError_AliasAndDecimal(t *testing.T) {
	t.Parallel()

	type req struct {
		Amount int             `json:"amount" validate:"amount"`
		Rate   decimal.Decimal `json:"rate" validate:"min=0"`
	}

	v := newTestValidator(t)
	v.RegisterAlias("amount", "min=0,max=100")

	assertInvalid(t, v, req{Amount: -1, Rate: decimal.NewFromInt(-1)},
		"amount must be 0 or greater, rate must be 0 or greater")
}

func TestValidation_DecimalBounds(t *testing.T) {
	t.Parallel()

	type gteReq struct {
		Value decimal.Decimal `json:"value" validate:"gte=1"`
	}
	type gtReq struct {
		Value decimal.Decimal `json:"value" validate:"gt=1"`
	}
	type lteReq struct {
		Value decimal.Decimal `json:"value" validate:"lte=0.1"`
	}

	v := newTestValidator(t)
	gte := func(d decimal.Decimal) any { return gteReq{d} }
	gt := func(d decimal.Decimal) any { return gtReq{d} }
	lte := func(d decimal.Decimal) any { return lteReq{d} }

	tests := []struct {
		name  string
		req   func(decimal.Decimal) any
		value decimal.Decimal
		valid bool
	}{
		{"gte just below", gte, decimal.RequireFromString("0.99999999999999999"), false},
		{"gte equal", gte, decimal.New(1, 0), true},
		{"gte just above", gte, decimal.RequireFromString("1.00000000000000001"), true},
		{"gt equal", gt, decimal.RequireFromString("1.00"), false},
		{"gt just above", gt, decimal.RequireFromString("1.00000000000000001"), true},
		{"gt above by about one float step", gt, decimal.RequireFromString("1.0000000000000002"), true},
		{"lte just below", lte, decimal.RequireFromString("0.09999999999999999999"), true},
		{"lte equal", lte, decimal.RequireFromString("0.1"), true},
		{"lte just above", lte, decimal.RequireFromString("0.10000000000000000001"), false},
		{"huge exponent", gte, decimal.New(1, 1_000_000_000), false},
		{"tiny exponent", lte, decimal.New(1, -1_000_000_000), false},
		{"overflows float64", gte, decimal.New(1000, 308), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := WithValidator(v, func(context.Context, any) (testRes, error) {
				return testRes{OK: true}, nil
			})(context.Background(), tt.req(tt.value))
			if (err == nil) != tt.valid {
				t.Errorf("WithValidator: valid = %v, want %v (err: %v)", err == nil, tt.valid, err)
			}

			err = WithVoidValidator(v, func(context.Context, any) error {
				return nil
			})(context.Background(), tt.req(tt.value))
			if (err == nil) != tt.valid {
				t.Errorf("WithVoidValidator: valid = %v, want %v (err: %v)", err == nil, tt.valid, err)
			}
		})
	}
}
