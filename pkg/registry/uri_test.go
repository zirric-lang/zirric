package registry

import "testing"

func TestCanonicalizeModuleSource(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   LogicalURI
	}{
		{
			name:   "https with git suffix",
			source: "https://github.com/zirric-lang/zirric.git",
			want:   "github.com.zirric_lang.zirric",
		},
		{
			name:   "https with trailing slash",
			source: "https://github.com/zirric-lang/zirric/",
			want:   "github.com.zirric_lang.zirric",
		},
		{
			name:   "already normalized",
			source: "github.com/zirric-lang/zirric",
			want:   "github.com.zirric_lang.zirric",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CanonicalizeModuleSource(tt.source)
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestJoinModuleURI(t *testing.T) {
	tests := []struct {
		name       string
		base       LogicalURI
		modulePath string
		want       LogicalURI
	}{
		{
			name:       "nested module path",
			base:       "github.com.zirric_lang.zirric",
			modulePath: "future/reflect",
			want:       "github.com.zirric_lang.zirric.future.reflect",
		},
		{
			name:       "single segment",
			base:       "github.com.zirric_lang.zirric",
			modulePath: "future",
			want:       "github.com.zirric_lang.zirric.future",
		},
		{
			name:       "empty module path",
			base:       "github.com.zirric_lang.zirric",
			modulePath: "",
			want:       "github.com.zirric_lang.zirric",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := JoinModuleURI(tt.base, tt.modulePath)
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}
