package validation

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/LOKE/pkg/errors"
	"github.com/LOKE/pkg/lokerpc"
	enlocale "github.com/go-playground/locales/en"
	ut "github.com/go-playground/universal-translator"
	"github.com/go-playground/validator/v10"
	en_translations "github.com/go-playground/validator/v10/translations/en"
	"github.com/shopspring/decimal"
)

// extraTranslations are the messages for tags that the validator library's
// English translations are missing.
var extraTranslations = map[string]string{
	"http_url":         "{0} must be a valid URL",
	"iso3166_1_alpha2": "{0} must be a valid two-letter country code",
	"timezone":         "{0} must be a valid time zone",
	"uuid_rfc4122":     "{0} must be a valid UUID",
}

// maxDecimalExponent is the largest exponent, in either direction, that is
// converted for validation. It covers the range of a float64.
const maxDecimalExponent = 308

// decimalToFloat converts d to the float64 that validation tags compare
// against. Comparisons are exact for bounds of up to 15 significant digits.
func decimalToFloat(d decimal.Decimal) float64 {
	// Converting expands 10^exponent, so a tiny payload like 1e1000000000 could
	// use hundreds of megabytes. NaN fails every bound.
	if exp := d.Exponent(); exp > maxDecimalExponent || exp < -maxDecimalExponent {
		return math.NaN()
	}

	f, exact := d.Float64()
	if exact || math.IsInf(f, 0) {
		return f
	}

	// Rounding can land d on a bound it is really above or below, such as
	// 0.99999999999999999 becoming 1. If so, step back to the side d is on.
	bound, err := decimal.NewFromString(strconv.FormatFloat(f, 'g', 15, 64))
	if err != nil || bound.InexactFloat64() != f {
		return f
	}
	switch d.Cmp(bound) {
	case -1:
		return math.Nextafter(f, math.Inf(-1))
	case 1:
		return math.Nextafter(f, math.Inf(1))
	default:
		return f
	}
}

type Validator struct {
	validate   *validator.Validate
	translator ut.Translator
}

func NewValidator() (*Validator, error) {
	validate := validator.New(validator.WithRequiredStructEnabled())
	validate.RegisterCustomTypeFunc(func(field reflect.Value) interface{} {
		if d, ok := field.Interface().(decimal.Decimal); ok {
			return decimalToFloat(d)
		}
		return nil
	}, decimal.Decimal{})
	validate.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "-" || name == "" {
			return fld.Name
		}
		return name
	})

	uni := ut.New(enlocale.New(), enlocale.New())
	trans, found := uni.GetTranslator("en")
	if !found {
		return nil, fmt.Errorf("failed to get english validator translator")
	}
	if err := en_translations.RegisterDefaultTranslations(validate, trans); err != nil {
		return nil, fmt.Errorf("failed to register validator translations: %w", err)
	}
	for tag, message := range extraTranslations {
		if err := validate.RegisterTranslation(tag, trans,
			func(t ut.Translator) error { return t.Add(tag, message, true) },
			func(t ut.Translator, fe validator.FieldError) string {
				msg, err := t.T(tag, fe.Field())
				if err != nil {
					return fe.Error()
				}
				return msg
			},
		); err != nil {
			return nil, fmt.Errorf("failed to register %s translation: %w", tag, err)
		}
	}

	return &Validator{
		validate:   validate,
		translator: trans,
	}, nil
}

func (v *Validator) RegisterStructValidation(fn validator.StructLevelFunc, types ...any) {
	v.validate.RegisterStructValidation(fn, types...)
}

func (v *Validator) RegisterAlias(alias, tags string) {
	v.validate.RegisterAlias(alias, tags)
}

func (v *Validator) translateError(err error) error {
	verrs, ok := errors.AsType[validator.ValidationErrors](err)
	if !ok || v.translator == nil {
		return err
	}

	var b strings.Builder
	for i, verr := range verrs {
		if i > 0 {
			b.WriteString(", ")
		}
		msg := verr.Translate(v.translator)
		if msg == verr.Error() {
			// Tags without a translation fall back to the raw error, which
			// includes Go type names.
			msg = verr.Field() + " is invalid"
		}
		b.WriteString(msg)
	}
	return errors.WrapWithPublicMessage(err, "invalid_argument", b.String())
}

func WithValidator[Req any, Res any](v *Validator, method lokerpc.StandardMethod[Req, Res]) lokerpc.StandardMethod[Req, Res] {
	return func(ctx context.Context, r Req) (Res, error) {
		if err := v.validate.Struct(r); err != nil {
			var res Res
			return res, v.translateError(err)
		}

		return method(ctx, r)
	}
}

func WithVoidValidator[Req any](v *Validator, method lokerpc.VoidMethod[Req]) lokerpc.VoidMethod[Req] {
	return func(ctx context.Context, r Req) error {
		if err := v.validate.Struct(r); err != nil {
			return v.translateError(err)
		}

		return method(ctx, r)
	}
}
