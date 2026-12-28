package talespire_test

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	talespire "github.com/kirkanoskun/antoine-talespire-map-generator"
	"github.com/kirkanoskun/antoine-talespire-map-generator/internal/catalogs"
	"github.com/kirkanoskun/antoine-talespire-map-generator/internal/prefab"
)

// This test lives outside package talespire: internal/catalogs imports it.
// A built-in is seated by its ground level: pieces below it are buried. The
// automatic level (the level with the most pieces) can be a roof or an upper
// floor, which would bury the house up to its roof, so every ground level must
// sit within a tile of the building's busiest floor, unless set by hand for a
// reason listed here.
func TestBuiltinGroundLevelsSitOnAFloor(t *testing.T) {
	onPurpose := map[string]string{
		"tt_fishing_village_houses_12_variations":      "houses on stilts: the ground is the beach under them",
		"tt_modular_settlement_10_chuch":               "the nave stands on a raised floor; the ground is the grass",
		"tt_ruined_castle":                             "seated at the foot of its hill, which then shows",
		"tt_modular_settlement_2_small_building_1":     "the series' ground floor is at 300; the largest floor is upstairs",
		"tt_modular_settlement_3_meidium_building_a_1": "the series' ground floor is at 300; the largest floor is upstairs",
		"tt_modular_settlement_4_meidium_building_b_1": "the series' ground floor is at 300; the largest floor is upstairs",
	}
	var entries []prefab.Entry
	if err := json.Unmarshal(talespire.PrefabCatalog(), &entries); err != nil {
		t.Fatal(err)
	}
	cat, _, err := catalogs.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if onPurpose[e.ID] != "" && e.GroundY != nil {
			continue // set by hand, for the reason given
		}
		b, err := prefab.Validate(e)
		if err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
		floors := map[int]int{}
		for _, l := range b.Slab.Layouts {
			a, ok := cat.ByID(base64.StdEncoding.EncodeToString(append([]byte{0, 0}, l.ID[:]...)))
			if !ok || a.Kind != "tile" || a.Size[2] > 0.5 {
				continue // only flat tiles: floors and ground
			}
			for _, p := range l.Instances {
				floors[p.Y]++
			}
		}
		busiest, n := -1, 0
		for y, c := range floors {
			if c > n || c == n && y < busiest {
				busiest, n = y, c
			}
		}
		if d := b.Info.GroundY - busiest; d > 100 || d < -100 {
			t.Errorf("%s is seated at %d, more than a tile from its busiest floor (%d): set its ground_y", e.ID, b.Info.GroundY, busiest)
		}
	}
}
