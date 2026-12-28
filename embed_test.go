package talespire

import (
	"encoding/json"
	"testing"

	"github.com/kirkanoskun/antoine-talespire-map-generator/internal/prefab"
	"github.com/kirkanoskun/antoine-talespire-map-generator/internal/slab"
)

// Every code added from a conversation must pass this check before publication.
func TestEmbeddedPrefabCatalogue(t *testing.T) {
	if _, err := prefab.Open("", PrefabCatalog()); err != nil {
		t.Fatal(err)
	}
}

// A built-in is one structure, not a kit of floors or modules laid side by
// side: the generator places it in one piece, so a kit would land as a row of
// loose floors. Pieces three or more empty tiles apart are separate structures.
func TestBuiltinBuildingsAreWhole(t *testing.T) {
	var entries []prefab.Entry
	if err := json.Unmarshal(PrefabCatalog(), &entries); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		s, err := slab.Decode(e.Code)
		if err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
		occupied := map[[2]int]bool{}
		for _, l := range s.Layouts {
			for _, p := range l.Instances {
				occupied[[2]int{p.X / 100, p.Z / 100}] = true
			}
		}
		var start [2]int
		for tile := range occupied {
			start = tile
			break
		}
		seen := map[[2]int]bool{start: true}
		stack := [][2]int{start}
		for len(stack) > 0 {
			tile := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for dx := -3; dx <= 3; dx++ {
				for dz := -3; dz <= 3; dz++ {
					n := [2]int{tile[0] + dx, tile[1] + dz}
					if occupied[n] && !seen[n] {
						seen[n] = true
						stack = append(stack, n)
					}
				}
			}
		}
		if len(seen) != len(occupied) {
			t.Errorf("%s is made of separate structures (%d of %d tiles reached from one piece)", e.ID, len(seen), len(occupied))
		}
	}
}
