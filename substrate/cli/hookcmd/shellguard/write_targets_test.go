package shellguard

import (
	"reflect"
	"testing"
)

// @verifies TC-TSK-27
func TestExtractShellMutationTargets(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want []string
	}{
		{
			name: "redirect_and_append",
			cmd:  `echo hi > src/ui/nav.ts && printf x >> tests/oracle/spec.test.ts`,
			want: []string{"src/ui/nav.ts", "tests/oracle/spec.test.ts"},
		},
		{
			name: "sed_in_place_and_tee",
			cmd:  `sed -i 's/a/b/' src/auth/login.test.ts && echo x | tee -a .goreleaser.yaml`,
			want: []string{"src/auth/login.test.ts", ".goreleaser.yaml"},
		},
		{
			name: "mv_cp_rm_touch",
			cmd:  `mv tmp.go pkg/a.go; cp a.go pkg/b.go; rm tests/old_test.go; touch docs/note.md`,
			want: []string{"pkg/a.go", "pkg/b.go", "tests/old_test.go", "docs/note.md"},
		},
		{
			name: "nested_sh_c_and_perl",
			cmd:  `sh -c "perl -pi -e 's/1/2/' src/auth/login.test.ts"`,
			want: []string{"src/auth/login.test.ts"},
		},
		{
			name: "ignores_quoted_gt_dev_null_and_read_sed",
			cmd:  `echo "a > b" 2>&1 > /dev/null && sed 's/a/b/' src/auth/login.ts`,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractShellMutationTargets(tc.cmd)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractShellMutationTargets(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}
