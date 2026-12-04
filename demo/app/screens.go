package app

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"time"

	larakit "github.com/larakitdev/larakit/go"
	"github.com/larakitdev/larakit/go/action"
	"go.laravel.com/model"
)

func Orders() *larakit.Resource[Order] {
	return larakit.For[Order]("orders", "Orders").Icon("cart").Group("Shop").GloballySearchable().
		Columns(
			larakit.Text("number", "Order").Sortable().Searchable().Copyable().NoWrap(),
			larakit.Text("customer.name", "Customer").Searchable().Description("customer.email"),
			larakit.Badge("status", "Status").Sortable().Colors(statusColors),
			larakit.Text("total", "Total").Money("USD").Sortable().End(),
			larakit.Text("placed_at", "Placed").DateTime().Sortable().NoWrap(),
			larakit.Text("tracking", "Tracking").Placeholder("—").Hidden(),
		).
		DefaultSort("-placed_at").
		Viewable().
		Form(fillOrder,
			larakit.Section("Order",
				larakit.TextInput("number", "Number").Disabled().HiddenOn(larakit.Create),
				larakit.SelectFrom[Customer]("customer_id", "Customer", "name", nil).Required().
					Creating(addCustomer, larakit.TextInput("name", "Name").Required(), larakit.TextInput("email", "Email").Email().Required()),
				larakit.Select("status", "Status").Choices(statuses...).Default("pending").Required(),
				larakit.TextInput("total", "Total").Numeric().Min(0).Step(0.01).Prefix("$").Default(0),
			).Columns(2),
			larakit.Section("Shipping",
				larakit.TextInput("tracking", "Tracking number").Placeholder("1Z 999 AA1 0123 4567").
					VisibleWhen("status", "shipped", "delivered").RequiredWhen("status", "shipped"),
				larakit.Textarea("note", "Note for the warehouse").Rows(3),
			),
		).
		Filters(
			larakit.SelectFilter[Order]("status", "Status", statuses...).Multiple(),
			larakit.SelectFilterFrom[Order, Customer]("customer", "Customer", "name", nil).Column("customer_id"),
			larakit.DateFilter[Order]("placed_at", "Placed"),
		).
		// A click on the row shows the order, so the row keeps the buttons small: an eye, and Edit in the menu.
		ViewButton(larakit.Button{IconOnly: true}).EditButton(larakit.Button{InMenu: true}).
		Actions(
			larakit.Ask("ship", "Mark as shipped", func(ctx context.Context, o *Order, in ShipInput) (string, error) {
				o.Status, o.Tracking = "shipped", in.Tracking
				return "Order " + o.Number + " is on its way.", model.Save(ctx, o)
			}, larakit.TextInput("tracking", "Tracking number").Required().Autofocus()).
				Icon("truck").Color("success").Authorize(func(_ context.Context, o *Order) bool { return o.Status == "paid" }),
			action.New("cancel", "Cancel", func(ctx context.Context, o *Order) (string, error) {
				o.Status = "cancelled"
				return "Order " + o.Number + " was cancelled.", model.Save(ctx, o)
			}).Icon("x").Danger().Confirm("Cancel this order? The customer is not charged.").
				Authorize(func(_ context.Context, o *Order) bool { return o.Status == "pending" || o.Status == "paid" }),
		).
		BulkActions(
			action.NewBulk("paid", "Mark as paid", func(ctx context.Context, orders []*Order) (string, error) {
				for _, o := range orders {
					o.Status = "paid"
					if err := model.Save(ctx, o); err != nil {
						return "", err
					}
				}
				return fmt.Sprintf("%d marked as paid.", len(orders)), nil
			}).Icon("credit-card").Authorize(func(_ context.Context, o *Order) bool { return o.Status == "pending" }),
		).
		Empty("No orders found", "Try another search or fewer filters.")
}

// fillOrder gives a new order the next number.
func fillOrder(in OrderInput, o *Order) {
	o.CustomerID, o.Status, o.Total, o.Tracking, o.Note = in.CustomerID, in.Status, in.Total, in.Tracking, in.Note
	if o.ID == 0 {
		o.PlacedAt = time.Now().UTC()
		o.Number = fmt.Sprintf("ORD-%d", o.PlacedAt.UnixMilli()%1000000+100000)
	}
}

func Products() *larakit.Resource[Product] {
	return larakit.For[Product]("products", "Products").Icon("package").Group("Shop").GloballySearchable().
		Columns(
			larakit.Image("image", "").Size(36),
			larakit.Text("name", "Name").Sortable().Searchable().Description("sku"),
			larakit.Text("category.name", "Category"),
			larakit.Text("price", "Price").Money("USD").Sortable().End(),
			larakit.Text("stock", "Stock").Number(0).Sortable().End(),
			larakit.Bool("active", "Active").Center(),
			larakit.Text("sku", "SKU").Searchable().Copyable().Hidden(),
			larakit.Text("updated_at", "Updated").Since().Sortable().Hidden(),
		).
		DefaultSort("name").
		Form(func(in ProductInput, p *Product) {
			p.Name, p.SKU, p.CategoryID, p.Description = in.Name, in.SKU, in.CategoryID, in.Description
			p.Price, p.Stock, p.Active, p.Image = in.Price, in.Stock, in.Active, in.Image
		},
			larakit.Section("Product",
				larakit.TextInput("name", "Name").Required().Autofocus(),
				larakit.TextInput("sku", "SKU").Required().Helper("The code on the shelf and the label."),
				larakit.SelectFrom[Category]("category_id", "Category", "name", nil).Required().
					Creating(addCategory, larakit.TextInput("name", "Name").Required()),
				larakit.Textarea("description", "Description").Rows(4).SpanFull(),
			).Columns(2),
			larakit.Section("Price and stock",
				larakit.TextInput("price", "Price").Numeric().Min(0).Step(0.01).Prefix("$").Required(),
				larakit.TextInput("stock", "In stock").Integer().Min(0).Suffix("pcs").Default(0),
				larakit.Toggle("active", "For sale").OnColor("success").Default(true).Helper("Hidden from the store when off."),
			).Columns(3),
			larakit.Section("Image",
				larakit.FileUpload("image", "Photo").Image().MaxSize(2048).Directory("products"),
			),
		).
		Filters(
			larakit.SelectFilterFrom[Product, Category]("category", "Category", "name", nil).Column("category_id"),
			larakit.YesNoFilter[Product]("active", "For sale"),
			larakit.ToggleFilter[Product]("low", "Running low", func(_ context.Context, q *model.Builder[Product]) *model.Builder[Product] {
				return q.Where("stock", "<", 10)
			}),
		).
		Deletable().
		BulkActions(action.NewBulk("hide", "Take off sale", func(ctx context.Context, products []*Product) (string, error) {
			for _, p := range products {
				p.Active = false
				if err := model.Save(ctx, p); err != nil {
					return "", err
				}
			}
			return fmt.Sprintf("%d taken off sale.", len(products)), nil
		}).Icon("archive"))
}

func Categories() *larakit.Resource[Category] {
	return larakit.For[Category]("categories", "Categories").Icon("tag").Group("Shop").
		Columns(larakit.Text("name", "Name").Sortable().Searchable()).
		DefaultSort("name").
		Form(func(in CategoryInput, c *Category) { c.Name = in.Name }, larakit.TextInput("name", "Name").Required()).
		Deletable().
		// A category that still has products stays.
		AllowDelete(func(ctx context.Context, c *Category) bool {
			n, err := model.Query[Product]().WhereEq("category_id", c.ID).Count(ctx)
			return err == nil && n == 0
		})
}

func Customers() *larakit.Resource[Customer] {
	return larakit.For[Customer]("customers", "Customers").Icon("users").Group("People").GloballySearchable().
		Columns(
			larakit.Text("name", "Name").Sortable().Searchable().Description("email"),
			larakit.Text("email", "Email").Searchable().Copyable().Hidden(),
			larakit.Text("phone", "Phone").Placeholder("—").Toggleable(),
			larakit.Text("city", "City").Sortable(),
			larakit.Text("country", "Country").Sortable(),
			larakit.Text("created_at", "Customer since").Date().Sortable().Toggleable(),
		).
		DefaultSort("name").
		Viewable().
		Form(func(in CustomerInput, c *Customer) { in.fill(c) },
			larakit.Section("Contact",
				larakit.TextInput("name", "Name").Required().Autocomplete("off"),
				larakit.TextInput("email", "Email").Email().Required(),
				larakit.TextInput("phone", "Phone").Tel(),
			).Columns(2),
			larakit.Section("Address",
				larakit.TextInput("city", "City"),
				larakit.Select("country", "Country", countries...).Searchable().Clearable(),
			).Columns(2),
		).
		Filters(larakit.SelectFilter[Customer]("country", "Country", choices(countries)...).Multiple()).
		Deletable().
		// A customer with orders stays, so the orders keep their customer.
		AllowDelete(func(ctx context.Context, c *Customer) bool {
			n, err := model.Query[Order]().WhereEq("customer_id", c.ID).Count(ctx)
			return err == nil && n == 0
		})
}

func choices(values []string) []larakit.Choice {
	list := make([]larakit.Choice, len(values))
	for i, v := range values {
		list[i] = larakit.Choice{Value: v, Label: v}
	}
	return list
}

// Orders that brought money in.
var earning = []string{"paid", "shipped", "delivered"}

// earned is one order as the revenue chart reads it.
type earned struct {
	PlacedAt time.Time
	Total    float64
}

var regions = []struct {
	name      string
	countries []string
}{
	{"European Union", []string{"Germany", "France", "Netherlands", "Spain"}},
	{"Turkey", []string{"Turkey"}},
	{"United Kingdom", []string{"United Kingdom"}},
	{"United States", []string{"United States"}},
}

type sold struct {
	PlacedAt time.Time
	Total    float64
	Status   string
}

// rising colors a change: green when it went up, red when it went down.
func rising(now, then float64) string {
	switch {
	case then == 0 || now == then:
		return ""
	case now > then:
		return "success"
	}
	return "danger"
}

func dashboard() []*larakit.Widget {
	inRange := func(ctx context.Context) *model.Builder[Order] {
		d := larakit.Dates(ctx)
		return model.Query[Order]().Where("placed_at", ">=", d.From).Where("placed_at", "<", d.Until)
	}
	// before is the same number of days just before the chosen ones, to compare with.
	before := func(ctx context.Context) *model.Builder[Order] {
		d := larakit.Dates(ctx)
		return model.Query[Order]().Where("placed_at", ">=", d.From.Add(-d.Until.Sub(d.From))).Where("placed_at", "<", d.From)
	}
	return []*larakit.Widget{
		larakit.Stats("overview", "Overview", func(ctx context.Context) ([]larakit.Stat, error) {
			// The database adds up; only the totals come here.
			revenue, err := inRange(ctx).WhereIn("status", earning).Sum[float64](ctx, "total")
			if err != nil {
				return nil, err
			}
			orders, err := inRange(ctx).Count(ctx)
			if err != nil {
				return nil, err
			}
			earlier, err := before(ctx).WhereIn("status", earning).Sum[float64](ctx, "total")
			if err != nil {
				return nil, err
			}
			earlierOrders, err := before(ctx).Count(ctx)
			if err != nil {
				return nil, err
			}
			paid, err := inRange(ctx).WhereIn("status", earning).Count(ctx)
			if err != nil {
				return nil, err
			}
			d := larakit.Dates(ctx)
			days := d.Days()
			// Each day's revenue and orders, for the small lines under the numbers.
			placed, err := inRange(ctx).Select("placed_at", "total", "status").Get[sold](ctx)
			if err != nil {
				return nil, err
			}
			perDay, countPerDay := make([]float64, len(days)), make([]float64, len(days))
			for _, o := range placed {
				if i := int(o.PlacedAt.Sub(d.From) / (24 * time.Hour)); i >= 0 && i < len(days) {
					countPerDay[i]++
					if slices.Contains(earning, o.Status) {
						perDay[i] += o.Total
					}
				}
			}
			customers, err := model.Query[Customer]().Where("created_at", ">=", d.From).Where("created_at", "<", d.Until).Count(ctx)
			if err != nil {
				return nil, err
			}
			return []larakit.Stat{
				{Label: "Revenue", Icon: "chart", Value: dollars(revenue), Note: trend(revenue, earlier, len(days)), Color: rising(revenue, earlier), Chart: perDay},
				{Label: "Orders", Icon: "cart", Value: orders, Screen: "orders", Note: trend(float64(orders), float64(earlierOrders), len(days)), Color: rising(float64(orders), float64(earlierOrders)), Chart: countPerDay},
				{Label: "Average order", Icon: "tag", Value: dollars(revenue / float64(max(paid, 1))), Note: fmt.Sprintf("from %d paid orders", paid)},
				{Label: "New customers", Icon: "users", Value: customers, Screen: "customers"},
			}, nil
		}).Wide(),
		larakit.LineChart("revenue", "Revenue per day", func(ctx context.Context) ([]larakit.Point, error) {
			d := larakit.Dates(ctx)
			days := d.Days()
			values := make([]float64, len(days))
			// Only the two columns the chart needs, and only in the chosen dates.
			orders, err := inRange(ctx).WhereIn("status", earning).Select("placed_at", "total").Get[earned](ctx)
			for _, o := range orders {
				if i := int(o.PlacedAt.Sub(d.From) / (24 * time.Hour)); i >= 0 && i < len(values) {
					values[i] += o.Total
				}
			}
			points := make([]larakit.Point, len(days))
			for i, day := range days {
				points[i] = larakit.Point{Label: day.Format("Jan 2"), Value: float64(int(values[i]*100)) / 100}
			}
			return points, err
		}),
		larakit.BarChart("by-status", "Orders by status", func(ctx context.Context) ([]larakit.Point, error) {
			var points []larakit.Point
			for _, s := range statuses {
				n, err := inRange(ctx).WhereEq("status", s.Value).Count(ctx)
				if err != nil {
					return nil, err
				}
				// Each bar opens the orders of its status, placed in the same dates.
				d := larakit.Dates(ctx)
				q := url.Values{"filter.status": {fmt.Sprint(s.Value)}, "filter.placed_at": {d.From.Format(time.DateOnly), d.Until.AddDate(0, 0, -1).Format(time.DateOnly)}}
				points = append(points, larakit.Point{Label: s.Label, Value: float64(n), Href: "orders?" + q.Encode()})
			}
			return points, nil
		}).Link("All orders", "orders"),
		larakit.ColumnChart("by-weekday", "Orders by weekday", func(ctx context.Context) ([]larakit.Point, error) {
			orders, err := inRange(ctx).Select("placed_at", "total").Get[earned](ctx)
			counts := make([]float64, 7)
			for _, o := range orders {
				counts[(int(o.PlacedAt.Weekday())+6)%7]++ // Monday first
			}
			points := make([]larakit.Point, 7)
			for i, day := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
				points[i] = larakit.Point{Label: day, Value: counts[i]}
			}
			return points, err
		}),
		larakit.DoughnutChart("by-region", "Customers by region", func(ctx context.Context) ([]larakit.Point, error) {
			var points []larakit.Point
			for _, r := range regions {
				n, err := model.Query[Customer]().WhereIn("country", r.countries).Count(ctx)
				if err != nil {
					return nil, err
				}
				// Each slice opens the customers of its countries.
				q := url.Values{"filter.country": r.countries}
				points = append(points, larakit.Point{Label: r.name, Value: float64(n), Href: "customers?" + q.Encode()})
			}
			return points, nil
		}).Link("All customers", "customers"),
		larakit.List("latest", "Latest orders", 6, func(_ context.Context, q *model.Builder[Order]) *model.Builder[Order] {
			return q.OrderByDesc("placed_at")
		},
			larakit.Text("number", "Order"), larakit.Text("customer.name", "Customer"),
			larakit.Badge("status", "Status").Colors(statusColors).Labels(statusLabels()), larakit.Text("total", "Total").Money("USD").End(),
		).Screen("orders").Link("View all", "orders?sort=-placed_at"),
		larakit.List("low-stock", "Running low", 6, func(_ context.Context, q *model.Builder[Product]) *model.Builder[Product] {
			return q.Where("stock", "<", 10).WhereEq("active", true).OrderBy("stock")
		}, larakit.Text("name", "Product"), larakit.Text("stock", "In stock").End()).Screen("products").Link("View all", "products?filter.low=on"),
	}
}

// trend compares a number with the one of the days before, such as "↑ 12% vs. previous 30 days".
func trend(now, then float64, days int) string {
	if then == 0 {
		return ""
	}
	change := (now - then) / then * 100
	arrow := "↑"
	if change < 0 {
		arrow, change = "↓", -change
	}
	return fmt.Sprintf("%s %.0f%% vs. previous %d days", arrow, change, days)
}

func statusLabels() map[string]string {
	labels := map[string]string{}
	for _, s := range statuses {
		labels[fmt.Sprint(s.Value)] = s.Label
	}
	return labels
}

func dollars(v float64) string {
	whole, cents := int64(v), int64(v*100)%100
	s := fmt.Sprint(whole)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return fmt.Sprintf("$%s.%02d", s, cents)
}
