package larakit

import (
	"reflect"
	"testing"
)

func TestFieldValueNilDefaults(t *testing.T) {
	type doc struct {
		Code     *string
		Markdown *string
		OTP      *string
		Tags     *[]string
	}
	modelType := reflect.TypeFor[doc]()
	record := &doc{}

	for _, tc := range []struct {
		field Field
		want  any
	}{
		{CodeEditor("code", "Code"), ""},
		{MarkdownEditor("markdown", "Markdown"), ""},
		{OneTimeCode("otp", "OTP"), ""},
		{TagsInput("tags", "Tags"), nil},
	} {
		p, err := resolve(modelType, tc.field.Key)
		if err != nil {
			t.Fatalf("resolve %s: %v", tc.field.Key, err)
		}
		tc.field.path = p
		if got := tc.field.value(record); got != tc.want {
			t.Errorf("%s.value(nil) = %#v, want %#v", tc.field.Type, got, tc.want)
		}
	}
}
