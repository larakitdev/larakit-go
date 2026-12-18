// Package models stands in for the app/models package of an application, so that the docs' Go examples compile:
// node docs/languages.mjs examples copies them into go/internal/doccheck and points their "app/models" import here.
//
// These are the models the docs use. An example may use any of them, and only them: add a model or a field here
// when a page needs one. Keep each the way a new Laravel Go application would write it.
package models

import (
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// User is the user model of a new application: someone who signs in.
type User struct {
	ID            int64
	Name          string
	Email         string
	Password      string  `json:"-"`
	RememberToken *string `json:"-"`
	TeamID        *int64
	CreatedAt     time.Time
	UpdatedAt     time.Time

	Team  *Team  `model:"belongs_to"`
	Posts []Post `model:"has_many"`
}

// AuthIdentifier, AuthPassword and AuthRememberToken make User the auth.Authenticatable that signs in.
func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

// Post is a blog post, written by a user, in a category, with tags and comments.
type Post struct {
	ID          int64
	UserID      int64
	CategoryID  *int64
	TeamID      *int64
	Title       string
	Slug        string
	Body        string
	Status      string
	Featured    bool
	Views       int64
	Rating      int64
	Cover       string
	Options     *db.JSON[map[string]string]
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time

	User     *User     `model:"belongs_to"`
	Category *Category `model:"belongs_to"`
	Tags     []Tag     `model:"belongs_to_many"`
	Comments []Comment `model:"has_many"`
}

// Category groups posts.
type Category struct {
	ID        int64
	Name      string
	Slug      string
	Sort      int64
	CreatedAt time.Time
	UpdatedAt time.Time

	Posts []Post `model:"has_many"`
}

// Tag is a word a post is tagged with.
type Tag struct {
	ID   int64
	Name string
}

// Comment is what a reader wrote under a post.
type Comment struct {
	ID        int64
	PostID    int64
	UserID    int64
	Body      string
	Approved  bool
	CreatedAt time.Time
	UpdatedAt time.Time

	Post *Post `model:"belongs_to"`
	User *User `model:"belongs_to"`
}

// Customer buys products.
type Customer struct {
	ID        int64
	TeamID    *int64
	Name      string
	Email     string
	Country   string
	CreatedAt time.Time
	UpdatedAt time.Time

	Orders []Order `model:"has_many"`
}

// Order is what a customer bought. Total is in cents.
type Order struct {
	ID         int64
	TeamID     *int64
	CustomerID int64
	Number     string
	Status     string
	Total      int64
	PlacedAt   time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time

	Customer *Customer `model:"belongs_to"`
	Items    *db.JSON[[]OrderLine]
}

// OrderLine is one line of an order: a product and how many of it.
type OrderLine struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

// Product is something for sale. Price is in cents.
type Product struct {
	ID        int64
	Name      string
	Sku       string
	Price     int64
	Stock     int64
	Active    bool
	Photo     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Team is a tenant: a group of people who share their records.
type Team struct {
	ID        int64
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time

	Users []User `model:"has_many"`
}

// PostInput is what the post form sends.
type PostInput struct {
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Body        string     `json:"body"`
	Status      string     `json:"status"`
	Featured    bool       `json:"featured"`
	UserID      int64      `json:"user_id"`
	CategoryID  *int64     `json:"category_id"`
	Tags        []int64    `json:"tags"`
	Cover       string     `json:"cover"`
	PublishedAt *time.Time `json:"published_at"`
}

func (f *PostInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(120)),
		rule.Field(&f.Slug, rule.Max(120)),
		rule.Field(&f.Body, rule.Max(5000)),
		rule.Field(&f.Status, rule.Required, rule.In("draft", "published")),
		rule.Field(&f.UserID, rule.Required, rule.Exists("users", "id")),
		rule.Field(&f.CategoryID, rule.Exists("categories", "id")),
		rule.Field(&f.Tags, rule.Each(rule.Exists("tags", "id"))),
		rule.Field(&f.Cover, rule.Max(255)),
	)
}

// CategoryInput is what the category form sends.
type CategoryInput struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (f *CategoryInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(60)),
		rule.Field(&f.Slug, rule.Required, rule.Max(60)),
	)
}

// TagInput is what the tag form sends.
type TagInput struct {
	Name string `json:"name"`
}

func (f *TagInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(40)))
}

// CommentInput is what the comment form sends.
type CommentInput struct {
	Body     string `json:"body"`
	Approved bool   `json:"approved"`
}

func (f *CommentInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Body, rule.Required, rule.Max(2000)))
}

// CustomerInput is what the customer form sends.
type CustomerInput struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Country string `json:"country"`
}

func (f *CustomerInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Country, rule.Max(2)),
	)
}

// OrderInput is what the order form sends.
type OrderInput struct {
	CustomerID int64       `json:"customer_id"`
	Number     string      `json:"number"`
	Status     string      `json:"status"`
	Total      int64       `json:"total"`
	Items      []OrderLine `json:"items"`
}

func (f *OrderInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.CustomerID, rule.Required, rule.Exists("customers", "id")),
		rule.Field(&f.Number, rule.Required, rule.Max(20)),
		rule.Field(&f.Status, rule.Required, rule.In("new", "paid", "shipped", "cancelled")),
		rule.Field(&f.Total, rule.Min(0)),
	)
}

// ProductInput is what the product form sends.
type ProductInput struct {
	Name   string `json:"name"`
	Sku    string `json:"sku"`
	Price  int64  `json:"price"`
	Stock  int64  `json:"stock"`
	Active bool   `json:"active"`
	Photo  string `json:"photo"`
}

func (f *ProductInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Sku, rule.Required, rule.Max(30)),
		rule.Field(&f.Price, rule.Min(0)),
		rule.Field(&f.Stock, rule.Min(0)),
		rule.Field(&f.Photo, rule.Max(255)),
	)
}

// UserInput is what the user form sends.
type UserInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (f *UserInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Email, rule.Required, rule.Email),
	)
}
