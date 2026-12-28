package content

import (
	"slices"
	"testing"
)

func TestCompareGames(t *testing.T) {
	games := []string{"1.21", "26.1", "1.9.4", "1.21.1", "1.9"}
	slices.SortFunc(games, CompareGames)
	if want := []string{"1.9", "1.9.4", "1.21", "1.21.1", "26.1"}; !slices.Equal(games, want) {
		t.Errorf("got %v", games)
	}
	if IsRelease("24w14a") || IsRelease("1.21-rc1") || !IsRelease("1.21.1") {
		t.Error("releases are told apart wrongly")
	}
}
