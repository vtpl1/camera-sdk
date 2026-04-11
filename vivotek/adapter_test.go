package vivotek

import (
	"reflect"
	"testing"
)

func TestParseChallenge(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want map[string]string
	}{
		{
			name: "empty",
			in:   "",
			want: map[string]string{},
		},
		{
			name: "Digest prefix only",
			in:   "Digest ",
			want: map[string]string{},
		},
		{
			name: "fully quoted realm and nonce",
			in:   `Digest realm="VIVOTEK", nonce="abcdef0123", qop="auth", opaque="xyz"`,
			want: map[string]string{
				"realm":  "VIVOTEK",
				"nonce":  "abcdef0123",
				"qop":    "auth",
				"opaque": "xyz",
			},
		},
		{
			name: "unquoted values mixed with quoted",
			in:   `Digest realm="r", nonce=n1, qop=auth`,
			want: map[string]string{
				"realm": "r",
				"nonce": "n1",
				"qop":   "auth",
			},
		},
		{
			name: "extra whitespace tolerated",
			in:   `Digest   realm = "r" ,  nonce = "n"`,
			want: map[string]string{"realm": "r", "nonce": "n"},
		},
		{
			name: "malformed segment without = is skipped",
			in:   `Digest realm="r", garbage, nonce="n"`,
			want: map[string]string{"realm": "r", "nonce": "n"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseChallenge(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseChallenge(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseKV(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want map[string]string
	}{
		{
			name: "empty body",
			in:   "",
			want: map[string]string{},
		},
		{
			name: "single line no quotes",
			in:   "system_info_modelname=FD9387",
			want: map[string]string{"system_info_modelname": "FD9387"},
		},
		{
			name: "single quoted value",
			in:   `system_info_modelname='FD9387'`,
			want: map[string]string{"system_info_modelname": "FD9387"},
		},
		{
			name: "double quoted value",
			in:   `system_info_modelname="FD9387"`,
			want: map[string]string{"system_info_modelname": "FD9387"},
		},
		{
			name: "multiple lines",
			in:   "a=1\nb='2'\nc=\"3\"\n",
			want: map[string]string{"a": "1", "b": "2", "c": "3"},
		},
		{
			name: "lines without equals are skipped",
			in:   "header line\nfoo=bar\n",
			want: map[string]string{"foo": "bar"},
		},
		{
			name: "trailing whitespace is trimmed",
			in:   "  foo  =  bar  \n",
			want: map[string]string{"foo": "bar"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseKV(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseKV(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestPTZDirection(t *testing.T) {
	tests := []struct {
		name string
		pan  float64
		tilt float64
		want string
	}{
		{"stop", 0, 0, "stop"},
		{"right", 1, 0, "right"},
		{"left", -1, 0, "left"},
		{"up", 0, 1, "up"},
		{"down", 0, -1, "down"},
		{"upright", 1, 1, "upright"},
		{"upleft", -1, 1, "upleft"},
		{"downright", 1, -1, "downright"},
		{"downleft", -1, -1, "downleft"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ptzDirection(tt.pan, tt.tilt); got != tt.want {
				t.Errorf("ptzDirection(%v, %v) = %q, want %q", tt.pan, tt.tilt, got, tt.want)
			}
		})
	}
}

func TestFindValue(t *testing.T) {
	kv := map[string]string{"a": "1"}
	if got := findValue(kv, "a"); got != "1" {
		t.Errorf("findValue hit = %q, want %q", got, "1")
	}
	if got := findValue(kv, "missing"); got != "" {
		t.Errorf("findValue miss = %q, want empty", got)
	}
}

// FuzzParseChallenge ensures the WWW-Authenticate digest parser is panic-free
// across arbitrary inputs. Invariant: every key in the result must be
// non-empty (parseChallenge should never produce a "" key).
func FuzzParseChallenge(f *testing.F) {
	seeds := []string{
		"",
		"Digest ",
		`Digest realm="VIVOTEK", nonce="abc", qop="auth"`,
		`realm=r, nonce=n`,
		`Digest realm="r"=, nonce=`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data string) {
		got := parseChallenge(data)
		for k := range got {
			if k == "" {
				t.Errorf("parseChallenge(%q) produced empty key", data)
			}
		}
	})
}
