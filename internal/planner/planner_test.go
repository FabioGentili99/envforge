package planner

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/FabioGentili99/envforge/internal/spec"
)

func TestPlan(t *testing.T) {
	s, err := spec.Parse([]byte(`
apiVersion: envforge/v1
name: shop
nodes:
  - name: api
    image: shop/api:1
    dependsOn: [db, cache]
    ports: ["8080:80"]
  - name: db
    image: postgres:17-alpine
    healthcheck: { cmd: pg_isready -h localhost }
  - name: cache
    image: redis:7-alpine
  - name: worker
    build: { git: https://github.com/u/shop, dir: worker }
    dependsOn: [db]
`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(s)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"postgres:17-alpine", "redis:7-alpine", "shop/api:1"}; !reflect.DeepEqual(p.Images, want) {
		t.Errorf("Images = %v, want %v (unique, sorted)", p.Images, want)
	}
	if want := []string{"worker ← https://github.com/u/shop.git#:worker"}; !reflect.DeepEqual(p.Builds, want) {
		t.Errorf("Builds = %v, want %v (build nodes are not pulled)", p.Builds, want)
	}
	if want := [][]string{{"db", "cache"}, {"api", "worker"}}; !reflect.DeepEqual(p.Waves, want) {
		t.Errorf("Waves = %v, want %v", p.Waves, want)
	}

	var buf bytes.Buffer
	p.Render(&buf)
	for _, want := range []string{"network envforge-shop", "wave 2:", "api  (after db, cache; ports 8080:80)", "db  (waits until healthy)", "build worker ←", "pull redis:7-alpine (if missing)"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("rendered plan missing %q:\n%s", want, buf.String())
		}
	}
}
