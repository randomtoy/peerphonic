package domain

// CollectionSearchScope is a query constraint. Only an unrestricted search
// includes results whose content has not yet been classified.
type CollectionSearchScope string

const (
	SearchAllCollections CollectionSearchScope = "all"
	SearchMusic          CollectionSearchScope = "music"
	SearchAudiobooks     CollectionSearchScope = "audiobook"
)

func (scope CollectionSearchScope) Includes(content ContentKind) bool {
	switch scope {
	case SearchAllCollections:
		return content == ContentMusic || content == ContentAudiobook || content == ContentUnknown
	case SearchMusic:
		return content == ContentMusic
	case SearchAudiobooks:
		return content == ContentAudiobook
	default:
		return false
	}
}

// CollectionSearchQuery carries search intent independently of the fields
// supported by a particular indexer.
type CollectionSearchQuery struct {
	Scope       CollectionSearchScope
	Text        string
	Artist      string
	Album       string
	Discography bool
	Author      string
	BookTitle   string
	Series      string
}
