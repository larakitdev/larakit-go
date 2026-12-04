// Package app is Larakit Shop: an admin panel for a small online store, with orders, products,
// categories and customers. It is open to everyone, so run it on your own machine, or as a
// public demo whose database is reset often.
package app

import (
	"context"
	"time"

	larakit "github.com/larakitdev/larakit/go"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

type Customer struct {
	ID        int64
	Name      string
	Email     string
	Phone     string
	City      string
	Country   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Category struct {
	ID   int64
	Name string
}

type Product struct {
	ID          int64
	CategoryID  int64
	Name        string
	SKU         string
	Description string
	Price       float64
	Stock       int64
	Active      bool
	Image       string
	CreatedAt   time.Time
	UpdatedAt   time.Time

	Category *Category `model:"belongs_to"`
}

type Order struct {
	ID         int64
	Number     string
	CustomerID int64
	Status     string
	Total      float64
	Tracking   string
	Note       string
	PlacedAt   time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time

	Customer *Customer `model:"belongs_to"`
}

// The steps of an order, in order.
var statuses = []larakit.Choice{
	{Value: "pending", Label: "Pending", Description: "Waiting for payment"},
	{Value: "paid", Label: "Paid", Description: "Ready to pack and ship"},
	{Value: "shipped", Label: "Shipped", Description: "On its way"},
	{Value: "delivered", Label: "Delivered"},
	{Value: "cancelled", Label: "Cancelled"},
}

var statusColors = map[string]string{"pending": "warning", "paid": "info", "shipped": "primary", "delivered": "success", "cancelled": "gray"}

var countries = []string{"Germany", "France", "Netherlands", "Spain", "Turkey", "United Kingdom", "United States"}

type CustomerInput struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	City    string `json:"city"`
	Country string `json:"country"`
}

func (f *CustomerInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(150)),
		rule.Field(&f.Phone, rule.Max(30)),
		rule.Field(&f.City, rule.Max(60)),
		rule.Field(&f.Country, rule.In(countries...)),
	)
}

func (in CustomerInput) fill(c *Customer) {
	c.Name, c.Email, c.Phone, c.City, c.Country = in.Name, in.Email, in.Phone, in.City, in.Country
}

type CategoryInput struct {
	Name string `json:"name"`
}

func (f *CategoryInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(60), rule.Unique("categories", "name")))
}

type ProductInput struct {
	Name        string  `json:"name"`
	SKU         string  `json:"sku"`
	CategoryID  int64   `json:"category_id"`
	Description string  `json:"description"`
	Price       float64 `json:"price"`
	Stock       int64   `json:"stock"`
	Active      bool    `json:"active"`
	Image       string  `json:"image"`
}

func (f *ProductInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.SKU, rule.Required, rule.Max(40)),
		rule.Field(&f.CategoryID, rule.Required, rule.Exists("categories", "id")),
		rule.Field(&f.Description, rule.Max(2000)),
		rule.Field(&f.Price, rule.Between(0, 100000.0)),
		rule.Field(&f.Stock, rule.Between[int64](0, 100000)),
		rule.Field(&f.Image, rule.Max(255)),
	)
}

type OrderInput struct {
	CustomerID int64   `json:"customer_id"`
	Status     string  `json:"status"`
	Total      float64 `json:"total"`
	Tracking   string  `json:"tracking"`
	Note       string  `json:"note"`
}

func (f *OrderInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CustomerID, rule.Required, rule.Exists("customers", "id")),
		rule.Field(&f.Status, rule.Required, rule.In("pending", "paid", "shipped", "delivered", "cancelled")),
		rule.Field(&f.Total, rule.Between(0, 1000000.0)),
		rule.Field(&f.Tracking, rule.Max(40)),
		rule.Field(&f.Note, rule.Max(1000)),
	)
}

// ShipInput is what "Mark as shipped" asks for.
type ShipInput struct {
	Tracking string `json:"tracking"`
}

func (f *ShipInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Tracking, rule.Required, rule.Max(40)))
}

func addCategory(ctx context.Context, in CategoryInput) (larakit.Choice, error) {
	c := Category{Name: in.Name}
	err := model.Create(ctx, &c)
	return larakit.Choice{Value: c.ID, Label: c.Name}, err
}

func addCustomer(ctx context.Context, in CustomerInput) (larakit.Choice, error) {
	var c Customer
	in.fill(&c)
	err := model.Create(ctx, &c)
	return larakit.Choice{Value: c.ID, Label: c.Name}, err
}
