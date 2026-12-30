package domain

import "testing"

func TestCollectionSearchScopeIncludes(t *testing.T) {
	for _, tc := range []struct {
		scope                     CollectionSearchScope
		music, audiobook, unknown bool
	}{
		{SearchAllCollections, true, true, true},
		{SearchMusic, true, false, false},
		{SearchAudiobooks, false, true, false},
		{"unknown", false, false, false},
	} {
		t.Run(string(tc.scope), func(t *testing.T) {
			for content, want := range map[ContentKind]bool{
				ContentMusic: tc.music, ContentAudiobook: tc.audiobook, ContentUnknown: tc.unknown,
			} {
				if got := tc.scope.Includes(content); got != want {
					t.Errorf("Includes(%q) = %v, want %v", content, got, want)
				}
			}
		})
	}
}
