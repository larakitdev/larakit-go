package larakit

import (
	"reflect"
	"strings"
	"testing"
)

type team struct {
	ID   int64
	Name string
}

func (team) TableName() string { return "squads" }

type person struct {
	ID       int64
	Name     string
	Age      int
	BossID   int64
	Boss     *person  `model:"belongs_to"`
	Squad    *team    `model:"belongs_to,foreign_key=crew,owner_key=code"`
	Friends  []person `model:"has_many"`
	Best     *person  `model:"has_one"`
	Filtered *person  `model:"belongs_to,scope=Active"`
}

func TestLocate(t *testing.T) {
	typ := reflect.TypeFor[person]()
	p, err := locate(typ, "boss.squad.name")
	want := []hop{{"people", "boss_id", "id"}, {"squads", "crew", "code"}}
	if err != nil || p.column != "name" || !p.text || !reflect.DeepEqual(p.hops, want) {
		t.Errorf("got %+v, %v", p, err)
	}
	if p, _ := locate(typ, "age"); p.text {
		t.Error("a number counts as text")
	}
	for _, key := range []string{"friends.name", "best.name", "filtered.name"} {
		if _, err := locate(typ, key); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: got %v", key, err)
		}
	}
}

func TestOnlyTextCanBeSearched(t *testing.T) {
	if err := For[person]("people", "People").Columns(Text("age", "Age").Searchable()).prepare(); err == nil {
		t.Error("a number column became searchable")
	}
}
