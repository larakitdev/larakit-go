package app

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"time"

	larakit "github.com/larakitdev/larakit/go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

// Options is the whole application. LARAKIT_FORM=dialog or drawer shows forms over the table instead
// of on pages of their own.
func Options() laravel.Options {
	return laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver},
		Migrations: Migrations,
		Packages: []laravel.Package{&larakit.Panel{
			Name: "Larakit Shop", Path: "/admin",
			// Everyone may enter. A real shop checks who is signed in.
			Access:    func(*web.Request) bool { return true },
			Screens:   []larakit.Screen{Orders(), Products(), Categories(), Customers()},
			Dashboard: dashboard(),
			Dates:     30,
			User: func(*web.Request) *larakit.Visitor {
				return &larakit.Visitor{Name: "Demo Admin", Detail: "admin@shop.test"}
			},
			Links:  []larakit.Link{{Label: "Larakit on GitHub", Href: "https://github.com/larakitdev/larakit", Icon: "code"}},
			Layout: larakit.Layout{Form: cmp.Or(os.Getenv("LARAKIT_FORM"), "page"), Groups: "collapsible"},
		}},
	}
}

var Migrations = []db.Migration{
	{Name: "2026_12_04_000001_create_shop_tables", Run: func(ctx context.Context) error {
		for _, table := range []struct {
			name string
			make func(t *schema.Blueprint)
		}{
			{"customers", func(t *schema.Blueprint) {
				t.ID()
				t.String("name").Index()
				t.String("email")
				t.String("phone").Default("")
				t.String("city").Default("")
				t.String("country").Default("").Index()
				t.Timestamps()
			}},
			{"categories", func(t *schema.Blueprint) { t.ID(); t.String("name").Unique() }},
			{"products", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("category_id").Index()
				t.String("name").Index()
				t.String("sku")
				t.Text("description")
				t.Double("price").Default(0)
				t.BigInteger("stock").Default(0).Index()
				t.Boolean("active").Default(true)
				t.String("image").Default("")
				t.Timestamps()
			}},
			{"orders", func(t *schema.Blueprint) {
				t.ID()
				t.String("number").Unique()
				t.ForeignID("customer_id").Index()
				t.String("status").Index()
				t.Double("total").Default(0)
				t.String("tracking").Default("")
				t.Text("note")
				t.Timestamp("placed_at").Index()
				t.Timestamps()
			}},
		} {
			if err := schema.Create(ctx, table.name, table.make); err != nil {
				return err
			}
		}
		return nil
	}},
	{Name: "2026_12_04_000002_fill_shop_tables", Run: fill},
}

var (
	firstNames = []string{"Emma", "Liam", "Sofia", "Noah", "Mia", "Lucas", "Elif", "Mehmet", "Chloé", "Hugo", "Lena", "Jonas", "Lucía", "Mateo", "Ava", "James", "Zeynep", "Can", "Sanne", "Daan"}
	lastNames  = []string{"Müller", "Martin", "de Vries", "García", "Yılmaz", "Smith", "Dubois", "Schmidt", "Jansen", "López", "Kaya", "Brown", "Bernard", "Weber", "Demir", "Taylor"}
	cities     = map[string][]string{
		"Germany": {"Berlin", "Hamburg", "Munich"}, "France": {"Paris", "Lyon"}, "Netherlands": {"Amsterdam", "Utrecht"},
		"Spain": {"Madrid", "Valencia"}, "Turkey": {"İstanbul", "İzmir", "Ankara"}, "United Kingdom": {"London", "Leeds"},
		"United States": {"New York", "Austin", "Seattle"},
	}
	catalog = map[string][]struct {
		name  string
		price float64
	}{
		"Coffee":      {{"House Blend Beans, 1 kg", 24.90}, {"Ethiopia Yirgacheffe, 250 g", 14.50}, {"Decaf Colombia, 500 g", 16.00}, {"Espresso Roast, 1 kg", 26.50}},
		"Brewing":     {{"Pour-over Dripper", 29.00}, {"Gooseneck Kettle", 59.00}, {"Paper Filters, 100 pcs", 6.90}, {"French Press, 1 l", 34.00}, {"Hand Grinder", 79.00}},
		"Tea":         {{"Sencha Green Tea, 100 g", 12.00}, {"Earl Grey, 100 g", 9.50}, {"Chamomile, 50 g", 7.00}},
		"Mugs & Cups": {{"Stoneware Mug, Sand", 18.00}, {"Double-wall Glass, 2 pcs", 22.00}, {"Travel Tumbler", 27.50}, {"Espresso Cups, 4 pcs", 32.00}},
		"Gift Sets":   {{"Morning Ritual Box", 69.00}, {"Tea Lover's Set", 45.00}, {"Gift Card $50", 50.00}},
		"Accessories": {{"Barista Scale", 49.00}, {"Milk Frother", 39.00}, {"Cleaning Tablets, 60 pcs", 11.00}},
	}
	// plain makes names fit in an email address.
	plain         = strings.NewReplacer(" ", "", "ü", "u", "é", "e", "í", "i", "ı", "i", "ç", "c", "ş", "s", "ğ", "g", "ö", "o")
	categoryOrder = []string{"Coffee", "Brewing", "Tea", "Mugs & Cups", "Gift Sets", "Accessories"}
)

// fill makes a shop that has run for three months: the same data on every machine.
func fill(ctx context.Context) error {
	r := rand.New(rand.NewPCG(2026, 12))
	now := time.Now().UTC().Truncate(time.Minute)
	ago := func(days float64) time.Time { return now.Add(-time.Duration(days * float64(24*time.Hour))) }

	var customers []Customer
	for i := range 48 {
		first, last := firstNames[i%len(firstNames)], lastNames[(i*7+i/len(firstNames))%len(lastNames)]
		country := countries[r.IntN(len(countries))]
		c := Customer{
			Name: first + " " + last, Email: plain.Replace(strings.ToLower(fmt.Sprintf("%s.%s%d@example.com", first, last, i))),
			Phone: fmt.Sprintf("+%d %03d %04d", 30+r.IntN(60), r.IntN(1000), r.IntN(10000)), Country: country,
			City: cities[country][r.IntN(len(cities[country]))], CreatedAt: ago(5 + float64(r.IntN(120))),
		}
		c.UpdatedAt = c.CreatedAt
		if err := model.Create(ctx, &c); err != nil {
			return err
		}
		customers = append(customers, c)
	}

	var products []Product
	for _, name := range categoryOrder {
		c := Category{Name: name}
		if err := model.Create(ctx, &c); err != nil {
			return err
		}
		for _, item := range catalog[name] {
			p := Product{
				CategoryID: c.ID, Name: item.name, Price: item.price, Active: r.IntN(12) > 0,
				SKU:         fmt.Sprintf("%s-%03d", strings.ToUpper(name[:3]), 100+len(products)),
				Description: "A favourite of our regulars. Ships within two working days.",
				Stock:       int64([]int{0, 3, 7, 12, 25, 40, 64, 120}[r.IntN(8)]),
				CreatedAt:   ago(100), UpdatedAt: ago(float64(r.IntN(30))),
			}
			if err := model.Create(ctx, &p); err != nil {
				return err
			}
			products = append(products, p)
		}
	}

	for i := range 260 {
		age := r.Float64() * 90
		// Old orders have arrived; new ones are on their way or not paid yet.
		status := "delivered"
		switch {
		case r.IntN(20) == 0:
			status = "cancelled"
		case age < 1.5:
			status = []string{"pending", "pending", "paid"}[r.IntN(3)]
		case age < 4:
			status = []string{"paid", "shipped", "shipped"}[r.IntN(3)]
		case age < 8:
			status = []string{"shipped", "delivered"}[r.IntN(2)]
		}
		total := 0.0
		for range 1 + r.IntN(4) {
			total += products[r.IntN(len(products))].Price * float64(1+r.IntN(2))
		}
		o := Order{
			Number: fmt.Sprintf("ORD-%d", 10001+i), CustomerID: customers[r.IntN(len(customers))].ID, Status: status,
			Total: float64(int(total*100)) / 100, PlacedAt: ago(age),
		}
		if status == "shipped" || status == "delivered" {
			o.Tracking = fmt.Sprintf("1Z%06d%08d", r.IntN(1000000), r.IntN(100000000))
		}
		o.CreatedAt, o.UpdatedAt = o.PlacedAt, o.PlacedAt
		if err := model.Create(ctx, &o); err != nil {
			return err
		}
	}
	return nil
}
