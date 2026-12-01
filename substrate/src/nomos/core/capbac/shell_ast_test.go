package capbac

import (
	"reflect"
	"testing"
)

func TestParseShellCommandSegments_WindowsDrivePathsAndPosixEscapes(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want [][]string
	}{
		{
			name: "unquoted windows drive path preserves backslashes",
			cmd:  `cd C:\Users\runneradmin\AppData\Local\Temp\repo\substrate && go install ./cmd/nomos`,
			want: [][]string{
				{"cd", `C:\Users\runneradmin\AppData\Local\Temp\repo\substrate`},
				{"go", "install", "./cmd/nomos"},
			},
		},
		{
			name: "double-quoted windows drive path preserves backslashes",
			cmd:  `cd "C:\Users\dev\repo\substrate" && C:\Users\dev\claimsctl close`,
			want: [][]string{
				{"cd", `C:\Users\dev\repo\substrate`},
				{`C:\Users\dev\claimsctl`, "close"},
			},
		},
		{
			name: "posix backslash command evasion still collapses",
			cmd:  `g\o install ./cmd/nomos && r\m -rf /`,
			want: [][]string{
				{"go", "install", "./cmd/nomos"},
				{"rm", "-rf", "/"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := ParseShellCommandSegments(tc.cmd)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseShellCommandSegments(%q) = %#v, want %#v", tc.cmd, got, tc.want)
			}
		})
	}
}
