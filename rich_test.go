package larakit

import "testing"

func TestCleanRich(t *testing.T) {
	cases := map[string]string{
		`<p onclick="steal()">Hi <strong>there</strong></p><script>alert(1)</script><img src=x onerror=alert(1)>`: `<p>Hi <strong>there</strong></p>`,
		`<a href="javascript:alert(1)">x</a>`:           `x`,
		`<a href="/orders/7">order</a>`:                 `<a href="/orders/7">order</a>`,
		`<a href="https://example.com">site</a>`:        `<a href="https://example.com" rel="noreferrer noopener" target="_blank">site</a>`,
		`<h2>Title</h2><ul><li>one</li></ul>`:           `<h2>Title</h2><ul><li>one</li></ul>`,
		`<iframe src="https://example.com"></iframe>ok`: `ok`,
		`<span style="color:red">red</span>`:            `<span>red</span>`,
	}
	for in, want := range cases {
		if got := cleanRich(in); got != want {
			t.Errorf("cleanRich(%q) = %q, want %q", in, got, want)
		}
	}
}
