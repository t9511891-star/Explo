package catalog

import "testing"

func TestCatalogueReindexSnapshotsSinglesCollectionIdentityMap(t *testing.T) {
	contains := func(values []string, wanted string) bool {
		for _, value := range values {
			if value == wanted {
				return true
			}
		}
		return false
	}
	if !contains(reindexTables, "music_artist_single_collection_ids") {
		t.Fatal("catalogue reindex does not rebuild the Singles collection identity map")
	}
	if !contains(reindexRestoreOrder, "music_artist_single_collection_ids") {
		t.Fatal("catalogue rollback does not restore the Singles collection identity map")
	}
}
