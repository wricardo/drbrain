package session

import (
	"encoding/json"
	"fmt"
	"testing"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// mutableCatalog returns whichever config it currently holds, so a test can
// edit a city between save and reload the way the catalogue does.
type mutableCatalog struct {
	id  string
	cfg *engine.CityConfig
}

func (c *mutableCatalog) DefaultID() string { return c.id }

func (c *mutableCatalog) Config(id, _ string) (*engine.CityConfig, error) {
	if id != c.id {
		return nil, fmt.Errorf("%w: %s", cityconfig.ErrNotFound, id)
	}
	return c.cfg, nil
}

func TestSaveFreezesTheCityItStartedFrom(t *testing.T) {
	cat := &mutableCatalog{id: "city", cfg: multiCityConfig("Before")}
	mgr := memoryManager(t, cat)
	sess, _, err := mgr.Create("freeze-session", 1, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.Snapshot().City.Name; got != "Before" {
		t.Fatalf("created city = %q", got)
	}
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	cat.cfg = multiCityConfig("After")
	mgr.Evict("freeze-session")
	reloaded, err := mgr.GetOrLoad("freeze-session")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Snapshot().City.Name; got != "Before" {
		t.Fatalf("reloaded city = %q, want the frozen one", got)
	}
	raw, err := reloaded.ConfigJSON()
	if err != nil {
		t.Fatal(err)
	}
	var decoded engine.CityConfig
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Name != "Before" {
		t.Fatalf("sessionConfig name = %q", decoded.Name)
	}
}

func TestSaveWithoutFrozenConfigLoadsFromTheCatalogueOnce(t *testing.T) {
	cat := &mutableCatalog{id: "city", cfg: multiCityConfig("Before")}
	mgr := memoryManager(t, cat)
	sess, _, err := mgr.Create("legacy-session", 1, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}

	// Rewrite the stored payload as an older save would have written it: no
	// city_config, only city_id.
	meta, blob, err := mgr.store.Load("legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(blob, &payload); err != nil {
		t.Fatal(err)
	}
	delete(payload, "city_config")
	blob, err = json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.store.Persist(meta, blob); err != nil {
		t.Fatal(err)
	}

	cat.cfg = multiCityConfig("After")
	mgr.Evict("legacy-session")
	reloaded, err := mgr.GetOrLoad("legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Snapshot().City.Name; got != "After" {
		t.Fatalf("legacy city = %q, want the catalogue's current one", got)
	}
	// Its next save freezes what it loaded.
	if err := reloaded.Save(); err != nil {
		t.Fatal(err)
	}
	cat.cfg = multiCityConfig("Third")
	mgr.Evict("legacy-session")
	reloaded, err = mgr.GetOrLoad("legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Snapshot().City.Name; got != "After" {
		t.Fatalf("re-frozen city = %q, want the config frozen by the last save", got)
	}
}
