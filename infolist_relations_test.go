package larakit_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type Order struct {
	ID       int64
	Number   string
	Customer string
	Status   string
}

type OrderItem struct {
	ID       int64
	OrderID  int64
	SKU      string
	Quantity int64
	Price    int64
	Position int64
}

type OrderItemInput struct {
	OrderID  *int64 `json:"order_id"`
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
	Price    int64  `json:"price"`
}

func (f *OrderItemInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.SKU, rule.Required, rule.Max(40)),
		rule.Field(&f.Quantity, rule.Required, rule.Between(1, 1000)),
		rule.Field(&f.Price, rule.Between(0, 1000000)),
	)
}

func fillOrderItem(in OrderItemInput, m *OrderItem) {
	if in.OrderID != nil {
		m.OrderID = *in.OrderID
	}
	m.SKU = in.SKU
	m.Quantity = in.Quantity
	m.Price = in.Price
}

func orderMigrations(o *laravel.Options) {
	o.Migrations = append(o.Migrations, db.Migration{
		Name: "2026_12_05_000010_orders_and_items",
		Run: func(ctx context.Context) error {
			if err := schema.Create(ctx, "orders", func(t *schema.Blueprint) {
				t.ID()
				t.String("number")
				t.String("customer")
				t.String("status")
			}); err != nil {
				return err
			}
			return schema.Create(ctx, "order_items", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("order_id")
				t.String("sku")
				t.Integer("quantity")
				t.Integer("price")
				t.Integer("position")
			})
		},
	})
}

func TestActionModalUpgrades(t *testing.T) {
	t.Run("modal fields omitted when unset and serialized when set", func(t *testing.T) {
		plain := action.New("plain", "Plain", func(context.Context, *app.Post) (string, error) { return "", nil })
		rawPlain, err := json.Marshal(plain.Info)
		if err != nil {
			t.Fatal(err)
		}
		var plainMap map[string]any
		if err := json.Unmarshal(rawPlain, &plainMap); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"eyebrow", "description", "slideOver", "modalWidth", "submitLabel", "cancelLabel"} {
			if _, ok := plainMap[k]; ok {
				t.Errorf("expected unset %q to be omitted, got %s", k, string(rawPlain))
			}
		}

		c := client(t, func(o *laravel.Options) {
			withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
				return posts.
					Actions(
						action.New("publish", "Publish", func(context.Context, *app.Post) (string, error) { return "ok", nil }).
							ModalEyebrow("Confirmation").
							ModalDescription("Publish this post to all readers.").
							SlideOver().
							ModalWidth("xl").
							ModalSubmitLabel("Publish now").
							ModalCancelLabel("Keep draft"),
					).
					BulkActions(
						action.NewBulk("archive-all", "Archive All", func(context.Context, []*app.Post) (string, error) { return "ok", nil }).
							ModalEyebrow("Bulk operation").
							ModalDescription("Archive selected posts.").
							SlideOver().
							ModalWidth("2xl").
							ModalSubmitLabel("Archive").
							ModalCancelLabel("Back"),
					)
			})
		})

		panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
		checks := map[string]any{
			"resources.0.actions.0.eyebrow":     "Confirmation",
			"resources.0.actions.0.description": "Publish this post to all readers.",
			"resources.0.actions.0.slideOver":   true,
			"resources.0.actions.0.modalWidth":  "xl",
			"resources.0.actions.0.submitLabel": "Publish now",
			"resources.0.actions.0.cancelLabel": "Keep draft",
			"resources.0.bulk.0.eyebrow":        "Bulk operation",
			"resources.0.bulk.0.description":    "Archive selected posts.",
			"resources.0.bulk.0.slideOver":      true,
			"resources.0.bulk.0.modalWidth":     "2xl",
			"resources.0.bulk.0.submitLabel":    "Archive",
			"resources.0.bulk.0.cancelLabel":    "Back",
		}
		for path, want := range checks {
			if got := dig(panel, path); got != want {
				t.Errorf("%s = %#v, want %#v", path, got, want)
			}
		}
	})

	t.Run("modalWidth validation", func(t *testing.T) {
		for _, w := range []string{"sm", "md", "lg", "xl", "2xl", "full"} {
			p := &larakit.Panel{
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Actions(
						action.New("act", "Act", func(context.Context, *app.Post) (string, error) { return "", nil }).ModalWidth(w),
					),
				},
			}
			if err := p.Check(); err != nil {
				t.Errorf("valid modalWidth %q failed Check(): %v", w, err)
			}
		}

		for _, tc := range []struct {
			name string
			res  *larakit.Resource[app.Post]
		}{
			{
				name: "action",
				res: larakit.For[app.Post]("posts", "Posts").Actions(
					action.New("act", "Act", func(context.Context, *app.Post) (string, error) { return "", nil }).ModalWidth("huge"),
				),
			},
			{
				name: "bulk",
				res: larakit.For[app.Post]("posts", "Posts").BulkActions(
					action.NewBulk("bulk", "Bulk", func(context.Context, []*app.Post) (string, error) { return "", nil }).ModalWidth("tiny"),
				),
			},
			{
				name: "header",
				res: larakit.For[app.Post]("posts", "Posts").HeaderActions(
					larakit.HeaderAction("hdr", "Header", func(context.Context) (string, error) { return "", nil }).ModalWidth("wide"),
				),
			},
		} {
			p := &larakit.Panel{
				Path:    "/admin",
				Access:  func(*web.Request) bool { return true },
				Screens: []larakit.Screen{tc.res},
			}
			if err := p.Check(); err == nil {
				t.Errorf("%s: expected invalid modalWidth to fail Check()", tc.name)
			}
		}
	})
}

func TestStandaloneInfolist(t *testing.T) {
	t.Run("entry look omitted when unset and all modifiers serialize", func(t *testing.T) {
		for _, e := range []larakit.Entry{
			larakit.TextEntry("title", "Title"),
			larakit.BadgeEntry("status", "Status"),
			larakit.BoolEntry("featured", "Featured"),
			larakit.IconEntry("icon", "Icon"),
			larakit.ImageEntry("cover", "Cover"),
			larakit.ColorEntry("color", "Color"),
			larakit.KeyValueEntry("meta", "Meta"),
			larakit.MarkdownEntry("md", "Markdown"),
			larakit.RichEntry("body", "Body"),
			larakit.CodeEntry("code", "Code"),
		} {
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatalf("marshal %s: %v", e.Type, err)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			if _, ok := m["look"]; ok {
				t.Errorf("entry %s: expected look to be omitted, got %s", e.Type, string(raw))
			}
		}

		e := larakit.BadgeEntry("status", "Status").
			DateTime().
			Prefix(">").
			Suffix("!").
			Limit(40).
			Copyable().
			Placeholder("N/A").
			Tooltip("Current status").
			Colors(map[string]string{"published": "success"}).
			Labels(map[string]string{"published": "Live"}).
			Icon("check").
			IconColor("success").
			Tone("primary").
			Span(2).
			Bulleted().
			VisibleWhen("featured", "true").
			HiddenWhen("status", "archived")

		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if dig(got, "look.format") != "datetime" ||
			dig(got, "look.prefix") != ">" ||
			dig(got, "look.suffix") != "!" ||
			dig(got, "look.limit") != float64(40) ||
			dig(got, "look.copyable") != true ||
			dig(got, "look.placeholder") != "N/A" ||
			dig(got, "look.tooltip") != "Current status" ||
			dig(got, "look.colors.published") != "success" ||
			dig(got, "look.labels.published") != "Live" ||
			dig(got, "look.icon") != "check" ||
			dig(got, "look.iconColor") != "success" ||
			dig(got, "look.color") != "primary" ||
			dig(got, "look.span") != float64(2) ||
			dig(got, "look.bulleted") != true {
			t.Fatalf("unexpected entry serialization: %s", string(raw))
		}
	})

	t.Run("standalone infolist without Form sets view=true and enforces AllowSee", func(t *testing.T) {
		allowSecret := false
		c := client(t, func(o *laravel.Options) {
			p := o.Packages[0].(*larakit.Panel)
			p.Screens = []larakit.Screen{
				larakit.For[app.Post]("posts", "Posts").
					Columns(
						larakit.Text("title", "Title"),
						larakit.Badge("status", "Status"),
					).
					Infolist(
						larakit.Section("Summary",
							larakit.Grid(2,
								larakit.TextEntry("title", "Title").Copyable().SpanFull(),
								larakit.BadgeEntry("status", "Status").Colors(map[string]string{"draft": "warning", "published": "success"}),
								larakit.BoolEntry("featured", "Featured").TrueIcon("check").FalseIcon("x"),
								larakit.TextEntry("user.name", "Author").Icon("user").IconColor("info"),
								larakit.TextEntry("priority", "Priority").Number(0).Suffix(" pts"),
								larakit.TextEntry("created_at", "Created").Since(),
								larakit.TextEntry("internal", "Internal Note").AllowSee(func(context.Context) bool { return allowSecret }),
							),
						).Icon("book"),
						larakit.Callout("Read-only view").Description("No form is configured.").Color("info"),
					).
					InfolistColumns(2),
			}
		})

		if _, err := db.Table("posts").WhereEq("id", 1).Update(c.Context(), db.Values{
			"internal": "top-secret-note",
			"featured": true,
			"priority": 7,
		}); err != nil {
			t.Fatal(err)
		}

		// Panel metadata: view is true, canCreate is false, infolist schema emitted, secret omitted.
		panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
		if got := dig(panel, "resources.0.view"); got != true {
			t.Fatalf("resources.0.view = %v, want true", got)
		}
		if got := dig(panel, "resources.0.canCreate"); got != false {
			t.Fatalf("resources.0.canCreate = %v, want false", got)
		}
		if got := dig(panel, "resources.0.infolist.columns"); got != float64(2) {
			t.Fatalf("infolist.columns = %v, want 2", got)
		}
		if got := dig(panel, "resources.0.infolist.items.0.type"); got != "section" {
			t.Fatalf("infolist.items.0.type = %v, want section", got)
		}
		entries, _ := dig(panel, "resources.0.infolist.entries").([]any)
		for _, raw := range entries {
			if dig(raw, "key") == "internal" {
				t.Fatalf("expected secret entry to be omitted from infolist.entries when AllowSee=false")
			}
		}

		// GET /{id}: returns infolist values, eager-loaded user.name, omits secret entry.
		show := c.GetJSON("/admin/api/posts/1").AssertOK().JSON[any]()
		if got := dig(show, "infolist.title"); got != "Post 01" {
			t.Errorf("infolist.title = %v, want Post 01", got)
		}
		if got := dig(show, "infolist.featured"); got != true {
			t.Errorf("infolist.featured = %v, want true", got)
		}
		if got := dig(show, "infolist.priority"); got != float64(7) {
			t.Errorf("infolist.priority = %v, want 7", got)
		}
		if got, _ := dig(show, "infolist.user.name").(string); got == "" {
			t.Errorf("expected eager-loaded infolist.user.name, got %v", dig(show, "infolist"))
		}
		if _, exists := dig(show, "infolist").(map[string]any)["internal"]; exists {
			t.Errorf("expected secret entry internal to be omitted when AllowSee=false")
		}

		// When AllowSee returns true, internal is included in both panel and show.
		allowSecret = true
		showAllowed := c.GetJSON("/admin/api/posts/1").AssertOK().JSON[any]()
		if got := dig(showAllowed, "infolist.internal"); got != "top-secret-note" {
			t.Errorf("infolist.internal = %v, want top-secret-note", got)
		}
	})

	t.Run("validation catches invalid icon, tone, path, and repeater sub-entries", func(t *testing.T) {
		type repModel struct {
			ID    int64
			Items []map[string]any
		}
		badPanels := map[string]*larakit.Panel{
			"invalid icon": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.TextEntry("title", "Title").Icon("does-not-exist"),
					),
				},
			},
			"invalid trueIcon": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.BoolEntry("featured", "Featured").TrueIcon("missing-icon"),
					),
				},
			},
			"invalid tone": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.TextEntry("title", "Title").Tone("neon"),
					),
				},
			},
			"invalid iconColor": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.TextEntry("title", "Title").IconColor("neon"),
					),
				},
			},
			"invalid badge colors": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.BadgeEntry("status", "Status").Colors(map[string]string{"draft": "neon"}),
					),
				},
			},
			"invalid path": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.TextEntry("no_such_col", "Missing"),
					),
				},
			},
			"empty repeater": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[repModel]("reps", "Reps").Infolist(
						larakit.RepeatableEntry("items", "Items"),
					),
				},
			},
			"repeater invalid sub-entry tone": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[repModel]("reps", "Reps").Infolist(
						larakit.RepeatableEntry("items", "Items",
							larakit.TextEntry("sku", "SKU").Tone("neon"),
						),
					),
				},
			},
			"repeater duplicate sub-entry keys": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[repModel]("reps", "Reps").Infolist(
						larakit.RepeatableEntry("items", "Items",
							larakit.TextEntry("sku", "SKU"),
							larakit.TextEntry("sku", "SKU 2"),
						),
					),
				},
			},
			"form field inside infolist": {
				Path:   "/admin",
				Access: func(*web.Request) bool { return true },
				Screens: []larakit.Screen{
					larakit.For[app.Post]("posts", "Posts").Infolist(
						larakit.Section("Bad", larakit.TextInput("title", "Title")),
					),
				},
			},
		}
		for name, p := range badPanels {
			if err := p.Check(); err == nil {
				t.Errorf("%s: expected Check() to return an error", name)
			}
		}
	})
}

func TestRelationManagerFullCRUDAndIsolation(t *testing.T) {
	canViewOrder := true
	allowPerm := map[string]bool{}
	denyPerms := false

	itemsResource := larakit.For[OrderItem]("order-items", "Order Items").
		Columns(
			larakit.Text("sku", "SKU").Sortable().Searchable().EditableText(),
			larakit.Text("quantity", "Qty").Sortable(),
			larakit.Text("price", "Price").Money("USD").Cents(),
		).
		Form(fillOrderItem,
			larakit.TextInput("sku", "SKU").Required(),
			larakit.TextInput("quantity", "Quantity").Integer().Required(),
			larakit.TextInput("price", "Price").Integer(),
		).
		Actions(
			action.New("double", "Double Qty", func(ctx context.Context, m *OrderItem) (string, error) {
				m.Quantity *= 2
				return "Doubled.", model.Save(ctx, m)
			}).Icon("plus"),
		).
		BulkActions(
			action.NewBulk("zero-price", "Zero Price", func(ctx context.Context, items []*OrderItem) (string, error) {
				for _, it := range items {
					it.Price = 0
					if err := model.Save(ctx, it); err != nil {
						return "", err
					}
				}
				return fmt.Sprintf("Zeroed %d.", len(items)), nil
			}),
		).
		Deletable().
		Reorderable("position").
		Exportable()

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Can = func(_ context.Context, permission string) bool {
			if !denyPerms {
				return true
			}
			return allowPerm[permission]
		}
		ordersResource := larakit.For[Order]("orders", "Orders").
			Columns(
				larakit.Text("number", "Order #"),
				larakit.Text("customer", "Customer"),
			).
			Infolist(
				larakit.TextEntry("number", "Order #"),
				larakit.TextEntry("customer", "Customer"),
				larakit.BadgeEntry("status", "Status"),
			).
			AllowViewRecord(func(_ context.Context, o *Order) bool {
				return canViewOrder || o.Number != "ORD-200"
			}).
			Relations(
				larakit.Relation[Order, OrderItem]("items", "Line Items", "order_id", itemsResource).Icon("list"),
			)
		p.Screens = []larakit.Screen{ordersResource}
	})

	ctx := c.Context()
	orderA := Order{Number: "ORD-100", Customer: "Alice", Status: "open"}
	orderB := Order{Number: "ORD-200", Customer: "Bob", Status: "open"}
	if err := model.Create(ctx, &orderA); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &orderB); err != nil {
		t.Fatal(err)
	}
	itemA1 := OrderItem{OrderID: orderA.ID, SKU: "SKU-A1", Quantity: 2, Price: 1000, Position: 1}
	itemA2 := OrderItem{OrderID: orderA.ID, SKU: "SKU-A2", Quantity: 1, Price: 2000, Position: 2}
	itemB1 := OrderItem{OrderID: orderB.ID, SKU: "SKU-B1", Quantity: 4, Price: 3000, Position: 1}
	for _, it := range []*OrderItem{&itemA1, &itemA2, &itemB1} {
		if err := model.Create(ctx, it); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Panel metadata exposes relations as RelationResource objects.
	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.0.relations.0.name"); got != "items" {
		t.Fatalf("relations.0.name = %v, want items", got)
	}
	if got := dig(panel, "resources.0.relations.0.icon"); got != "list" {
		t.Fatalf("relations.0.icon = %v, want list", got)
	}
	if got := dig(panel, "resources.0.relations.0.foreignKey"); got != "order_id" {
		t.Fatalf("relations.0.foreignKey = %v, want order_id", got)
	}
	if got := dig(panel, "resources.0.relations.0.relation"); got != "items" {
		t.Fatalf("relations.0.relation = %v, want items", got)
	}
	if got := dig(panel, "resources.0.relations.0.canCreate"); got != true {
		t.Fatalf("relations.0.canCreate = %v, want true", got)
	}

	// 2. Scoped list for Parent A and Parent B.
	listA := c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderA.ID)).AssertOK().JSON[any]()
	if got := dig(listA, "total"); got != float64(2) {
		t.Fatalf("Parent A items total = %v, want 2", got)
	}
	listB := c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderB.ID)).AssertOK().JSON[any]()
	if got := dig(listB, "total"); got != float64(1) {
		t.Fatalf("Parent B items total = %v, want 1", got)
	}
	if got := dig(listB, "data.0.cells.sku"); got != "SKU-B1" {
		t.Fatalf("Parent B item sku = %v, want SKU-B1", got)
	}

	// 3. Create child under Parent A with spoofed order_id pointing to Parent B: FK is forced to Parent A.
	created := c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderA.ID), map[string]any{
		"order_id": orderB.ID,
		"sku":      "SKU-A3",
		"quantity": 3,
		"price":    1500,
	}).AssertStatus(http.StatusCreated).JSON[any]()
	createdID := fmt.Sprint(dig(created, "id"))
	stored, err := model.Query[OrderItem]().WhereEq("sku", "SKU-A3").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored.OrderID != orderA.ID {
		t.Fatalf("created OrderItem.OrderID = %d, want %d (spoofed FK must be overridden)", stored.OrderID, orderA.ID)
	}

	// 4. Show & Edit child under Parent A (including spoofed order_id on edit).
	showA := c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%s", orderA.ID, createdID)).AssertOK().JSON[any]()
	ver, _ := dig(showA, "version").(string)
	if ver == "" {
		t.Fatalf("expected non-empty version in relation show")
	}
	c.WithHeader("X-Larakit-Version", ver).
		PutJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%s", orderA.ID, createdID), map[string]any{
			"order_id": orderB.ID,
			"sku":      "SKU-A3-EDIT",
			"quantity": 5,
			"price":    1800,
		}).AssertOK()
	stored, err = model.Query[OrderItem]().WhereEq("id", stored.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored.SKU != "SKU-A3-EDIT" || stored.OrderID != orderA.ID {
		t.Fatalf("edited item = %+v, want SKU-A3-EDIT under order %d", stored, orderA.ID)
	}

	// 5. Inline cell edit, custom action, reorder, export on Parent A.
	c.PatchJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%s/cell", orderA.ID, createdID), map[string]any{
		"column": "sku",
		"value":  "SKU-A3-INLINE",
	}).AssertOK()
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%s/actions/double", orderA.ID, createdID), map[string]any{}).AssertOK()
	stored, err = model.Query[OrderItem]().WhereEq("id", stored.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored.SKU != "SKU-A3-INLINE" || stored.Quantity != 10 {
		t.Fatalf("after inline+action = %+v, want SKU-A3-INLINE qty 10", stored)
	}

	expRes := c.Get(fmt.Sprintf("/admin/api/orders/%d/relations/items/export", orderA.ID)).AssertOK()
	csvBody := expRes.Body
	if !strings.Contains(csvBody, "SKU-A1") || strings.Contains(csvBody, "SKU-B1") {
		t.Fatalf("export leaked or missed rows:\n%s", csvBody)
	}

	// 6. Strict cross-parent isolation: Parent A MUST NOT view, edit, cell-edit, act on, reorder, or delete Parent B's child.
	c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%d", orderA.ID, itemB1.ID)).AssertStatus(http.StatusNotFound)
	c.WithHeader("X-Larakit-Version", ver).
		PutJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%d", orderA.ID, itemB1.ID), map[string]any{
			"sku":      "HACKED",
			"quantity": 1,
			"price":    1,
		}).AssertStatus(http.StatusNotFound)
	c.PatchJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%d/cell", orderA.ID, itemB1.ID), map[string]any{
		"column": "sku",
		"value":  "HACKED",
	}).AssertStatus(http.StatusNotFound)
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%d/actions/double", orderA.ID, itemB1.ID), map[string]any{}).AssertStatus(http.StatusNotFound)
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%d/actions/delete", orderA.ID, itemB1.ID), map[string]any{}).AssertStatus(http.StatusNotFound)
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/reorder", orderA.ID), map[string]any{
		"ids": []string{fmt.Sprint(itemA1.ID), fmt.Sprint(itemB1.ID)},
	}).AssertStatus(http.StatusNotFound)
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/bulk/delete", orderA.ID), map[string]any{
		"ids": []string{fmt.Sprint(itemB1.ID)},
	}).AssertStatus(http.StatusNotFound)

	// Mixed bulk action with Parent A + Parent B child IDs: only Parent A's child is affected; Parent B's child is untouched.
	mixedBulk := c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/bulk/zero-price", orderA.ID), map[string]any{
		"ids": []string{createdID, fmt.Sprint(itemB1.ID)},
	}).AssertOK().JSON[any]()
	if got := dig(mixedBulk, "done"); got != float64(1) {
		t.Errorf("mixed bulk done = %v, want 1", got)
	}
	checkB, err := model.Query[OrderItem]().WhereEq("id", itemB1.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if checkB.SKU != "SKU-B1" || checkB.Quantity != 4 || checkB.Price != 3000 {
		t.Fatalf("Parent B child was modified across parents: %+v", checkB)
	}

	// Delete Parent A's created child via relation delete action.
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items/%s/actions/delete", orderA.ID, createdID), map[string]any{}).AssertOK()
	if n, err := model.Query[OrderItem]().WhereEq("id", stored.ID).Count(ctx); err != nil || n != 0 {
		t.Fatalf("expected created child to be deleted, count=%d err=%v", n, err)
	}

	// Non-existent parent or forbidden parent record returns 404.
	c.GetJSON("/admin/api/orders/99999/relations/items").AssertStatus(http.StatusNotFound)
	canViewOrder = false
	c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderB.ID)).AssertStatus(http.StatusNotFound)
	canViewOrder = true

	// Permission gate enforcement on child resource.
	denyPerms = true
	allowPerm["orders.view"] = true
	c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderA.ID)).AssertStatus(http.StatusForbidden)
	allowPerm["order-items.view"] = true
	c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderA.ID)).AssertOK()
	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/items", orderA.ID), map[string]any{
		"sku": "NO-PERM", "quantity": 1, "price": 100,
	}).AssertStatus(http.StatusForbidden)
	denyPerms = false
}

func TestRelationManagerValidation(t *testing.T) {
	child := larakit.For[OrderItem]("order-items", "Items").Columns(larakit.Text("sku", "SKU"))
	bad := map[string]larakit.RelationSpec[Order]{
		"invalid name": larakit.HasMany[Order, OrderItem]("Bad Name", "Items", "order_id", child),
		"empty label":  larakit.HasMany[Order, OrderItem]("items", "", "order_id", child),
		"missing fk":   larakit.HasMany[Order, OrderItem]("items", "Items", "missing_fk", child),
		"nil child":    larakit.HasMany[Order, OrderItem]("items", "Items", "order_id", nil),
		"bad icon":     larakit.HasMany[Order, OrderItem]("items", "Items", "order_id", child).Icon("not-a-real-icon"),
	}
	for name, rel := range bad {
		p := &larakit.Panel{
			Path:   "/admin",
			Access: func(*web.Request) bool { return true },
			Screens: []larakit.Screen{
				larakit.For[Order]("orders", "Orders").Relations(rel),
			},
		}
		if err := p.Check(); err == nil {
			t.Errorf("%s: expected Check() to fail", name)
		}
	}

	dup := &larakit.Panel{
		Path:   "/admin",
		Access: func(*web.Request) bool { return true },
		Screens: []larakit.Screen{
			larakit.For[Order]("orders", "Orders").Relations(
				larakit.Relation[Order, OrderItem]("items", "Items 1", "order_id", child),
				larakit.Relation[Order, OrderItem]("items", "Items 2", "order_id", child),
			),
		},
	}
	if err := dup.Check(); err == nil {
		t.Errorf("duplicate relation name: expected Check() to fail")
	}
}

func TestRelationManagerScopeAndPrepareSetParent(t *testing.T) {
	itemsRes := larakit.For[OrderItem]("order-items", "Order Items").
		Columns(larakit.Text("sku", "SKU"), larakit.Text("quantity", "Qty")).
		Form(fillOrderItem,
			larakit.TextInput("sku", "SKU").Required(),
			larakit.TextInput("quantity", "Quantity").Integer().Required(),
		)

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		ordersRes := larakit.For[Order]("orders", "Orders").
			Columns(larakit.Text("number", "Number")).
			Relations(
				larakit.HasMany[Order, OrderItem]("bulk-items", "Bulk Items", "order_id", itemsRes).
					PrepareSetParent(func(parentID string, m *OrderItem) {
						var pid int64
						fmt.Sscan(parentID, &pid)
						m.OrderID = pid
						if m.Price == 0 {
							m.Price = 999
						}
					}).
					Scope(func(_ context.Context, q *model.Builder[OrderItem], _ *Order) *model.Builder[OrderItem] {
						return q.Where("quantity", ">=", 5)
					}),
			)
		p.Screens = []larakit.Screen{ordersRes, itemsRes}
	})

	ctx := c.Context()
	ord := Order{Number: "ORD-SCOPE", Customer: "Cara", Status: "open"}
	if err := model.Create(ctx, &ord); err != nil {
		t.Fatal(err)
	}
	small := OrderItem{OrderID: ord.ID, SKU: "SMALL", Quantity: 1, Price: 100, Position: 1}
	large := OrderItem{OrderID: ord.ID, SKU: "LARGE", Quantity: 10, Price: 200, Position: 2}
	if err := model.Create(ctx, &small); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &large); err != nil {
		t.Fatal(err)
	}

	got := c.GetJSON(fmt.Sprintf("/admin/api/orders/%d/relations/bulk-items", ord.ID)).AssertOK().JSON[any]()
	if dig(got, "total") != float64(1) || dig(got, "data.0.cells.sku") != "LARGE" {
		t.Fatalf("scoped relation returned unexpected rows: %v", got)
	}

	c.PostJSON(fmt.Sprintf("/admin/api/orders/%d/relations/bulk-items", ord.ID), map[string]any{
		"sku":      "CUSTOM-FK",
		"quantity": 7,
	}).AssertStatus(http.StatusCreated)
	created, err := model.Query[OrderItem]().WhereEq("sku", "CUSTOM-FK").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if created.OrderID != ord.ID || created.Price != 999 {
		t.Fatalf("PrepareSetParent did not run as expected: %+v", created)
	}
}

// ItemOfAnOrder is a child's input type that needs the parent's key, as the child's own form often does.
type ItemOfAnOrder struct {
	OrderID  int64  `json:"order_id"`
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

func (f *ItemOfAnOrder) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.OrderID, rule.Required),
		rule.Field(&f.SKU, rule.Required),
	)
}

// The child's form gets the parent's key from the page, before its rules run, and the parent is at hand.
func TestRelationManagerFormsGetTheParent(t *testing.T) {
	var seen string
	items := larakit.For[OrderItem]("order-items", "Order Items").
		Columns(larakit.Text("sku", "SKU")).
		Form(func(in ItemOfAnOrder, m *OrderItem) {
			m.OrderID, m.SKU, m.Quantity = in.OrderID, in.SKU, in.Quantity
		},
			larakit.TextInput("sku", "SKU").Required(),
			larakit.TextInput("quantity", "Quantity").Integer(),
		).
		Actions(action.New("whose", "Whose", func(ctx context.Context, _ *OrderItem) (string, error) {
			if o, ok := larakit.ParentRecord[Order](ctx); ok {
				seen = o.Number
			}
			return "", nil
		}))
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Screens = []larakit.Screen{larakit.For[Order]("orders", "Orders").
			Columns(larakit.Text("number", "Number")).
			Relations(larakit.HasMany[Order, OrderItem]("items", "Items", "order_id", items))}
	})
	ctx := c.Context()
	mine, other := Order{Number: "ORD-MINE", Status: "open"}, Order{Number: "ORD-OTHER", Status: "open"}
	if err := model.Create(ctx, &mine); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &other); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/admin/api/orders/%d/relations/items", mine.ID)
	// The visitor's own order_id is not taken.
	c.PostJSON(base, map[string]any{"sku": "KEYED", "quantity": 1, "order_id": other.ID}).AssertStatus(http.StatusCreated)
	made, err := model.Query[OrderItem]().WhereEq("sku", "KEYED").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if made.OrderID != mine.ID {
		t.Fatalf("the item belongs to order %d, want %d", made.OrderID, mine.ID)
	}
	c.PostJSON(fmt.Sprintf("%s/%d/actions/whose", base, made.ID), map[string]any{}).AssertOK()
	if seen != "ORD-MINE" {
		t.Errorf("ParentRecord in an action: %q", seen)
	}
	if _, ok := larakit.ParentRecord[Order](context.Background()); ok {
		t.Error("a parent outside a relation manager's request")
	}
}
