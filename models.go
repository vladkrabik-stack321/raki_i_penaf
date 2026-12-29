package main

import "time"

// Category is a menu category. Top-level categories group leaf categories.
type Category struct {
	ID           int64      `json:"id"`
	ParentID     *int64     `json:"parent_id,omitempty"`
	Name         string     `json:"name"`
	Slug         string     `json:"slug"`
	Description  string     `json:"description,omitempty"`
	SortOrder    int        `json:"sort_order"`
	Active       bool       `json:"active"`
	ProductCount int        `json:"product_count,omitempty"`
	Children     []Category `json:"children,omitempty"`
}

// Nutrition holds KBJU values per 100 g of a dish.
type Nutrition struct {
	Calories float64 `json:"calories"`
	Protein  float64 `json:"protein"`
	Fat      float64 `json:"fat"`
	Carbs    float64 `json:"carbs"`
}

// ProductVariant is a sellable unit of a product: size, weight or volume.
type ProductVariant struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Weight    string     `json:"weight"`
	Price     int64      `json:"price"`
	SaleMode  string     `json:"sale_mode,omitempty"`
	Available bool       `json:"available"`
	SortOrder int        `json:"sort_order"`
	KBJU      *Nutrition `json:"kbju,omitempty"`
}

// Product is a menu item exposed by both the public and admin APIs.
type Product struct {
	ID            int64            `json:"id"`
	CategoryID    int64            `json:"category_id"`
	Category      string           `json:"category"`
	CategorySlug  string           `json:"category_slug"`
	Group         string           `json:"group"`
	GroupSlug     string           `json:"group_slug"`
	Name          string           `json:"name"`
	Description   string           `json:"description"`
	PriceMin      int64            `json:"price_min"`
	PriceMax      int64            `json:"price_max"`
	PriceDisplay  string           `json:"price_display"`
	ImageURL      string           `json:"image_url"`
	Badge         string           `json:"badge"`
	Available     bool             `json:"available"`
	Featured      bool             `json:"featured"`
	SortOrder     int              `json:"sort_order"`
	Variants      []ProductVariant `json:"variants,omitempty"`
	Preparations  []string         `json:"preparation_options,omitempty"`
	CreatedAt     string           `json:"created_at,omitempty"`
	UpdatedAt     string           `json:"updated_at,omitempty"`
	VariantPrices string           `json:"-"`
}

// CategoryOption is a flat category entry for selects in the admin panel.
type CategoryOption struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parent_id,omitempty"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Path     string `json:"path"`
	Active   bool   `json:"active"`
}

// OrderLine is a frozen copy of a cart position inside an order.
type OrderLine struct {
	ProductID   int64  `json:"product_id"`
	VariantID   int64  `json:"variant_id,omitempty"`
	Name        string `json:"name"`
	VariantName string `json:"variant_name,omitempty"`
	Preparation string `json:"preparation,omitempty"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int64  `json:"unit_price"`
	LineTotal   int64  `json:"line_total"`
}

// Order is the admin representation of an order.
type Order struct {
	ID            int64       `json:"id"`
	PublicCode    string      `json:"public_code"`
	CustomerName  string      `json:"customer_name"`
	Phone         string      `json:"phone"`
	Fulfillment   string      `json:"fulfillment"`
	Address       string      `json:"address"`
	Comment       string      `json:"comment"`
	PaymentMethod string      `json:"payment_method"`
	PaymentStatus string      `json:"payment_status"`
	Status        string      `json:"status"`
	Total         int64       `json:"total"`
	Source        string      `json:"source"`
	CreatedAt     string      `json:"created_at"`
	UpdatedAt     string      `json:"updated_at"`
	Items         []OrderLine `json:"items"`
}

// CartItem is a line in the server-side cart.
type CartItem struct {
	ID          int64  `json:"id"`
	VariantID   int64  `json:"variant_id"`
	ProductID   int64  `json:"product_id"`
	ProductName string `json:"product_name"`
	VariantName string `json:"variant_name"`
	ImageURL    string `json:"image_url,omitempty"`
	Preparation string `json:"preparation,omitempty"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int64  `json:"price"`
	LineTotal   int64  `json:"total"`
	Available   bool   `json:"available"`
}

// Cart is the server-side cart returned by the cart API.
type Cart struct {
	Token string     `json:"token,omitempty"`
	Items []CartItem `json:"items"`
	Total int64      `json:"total"`
	Count int        `json:"count"`
}

// SiteSettings is editable storefront information.
type SiteSettings struct {
	SiteName     string `json:"site_name"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	DeliveryNote string `json:"delivery_note"`
	VK           string `json:"vk"`
}

// StaffUser is an admin panel account.
type StaffUser struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
}

// OrderStatusHistory is a single status transition record.
type OrderStatusHistory struct {
	OldStatus string `json:"old_status"`
	NewStatus string `json:"new_status"`
	ChangedBy string `json:"changed_by"`
	CreatedAt string `json:"created_at"`
}

type ProductInput struct {
	CategoryID   int64                 `json:"category_id"`
	Category     string                `json:"category"`
	Name         string                `json:"name"`
	Description  string                `json:"description"`
	PriceMin     int64                 `json:"price_min"`
	PriceMax     int64                 `json:"price_max"`
	PriceDisplay string                `json:"price_display"`
	ImageURL     string                `json:"image_url"`
	Badge        string                `json:"badge"`
	Available    *bool                 `json:"available"`
	Featured     bool                  `json:"featured"`
	SortOrder    int                   `json:"sort_order"`
	Variants     []ProductVariantInput `json:"variants"`
	Preparations []string              `json:"preparations"`
}

type ProductVariantInput struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Weight    string     `json:"weight"`
	Price     int64      `json:"price"`
	SaleMode  string     `json:"sale_mode"`
	Available *bool      `json:"available"`
	SortOrder int        `json:"sort_order"`
	KBJU      *Nutrition `json:"kbju"`
}

type CategoryInput struct {
	ParentID    *int64 `json:"parent_id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	Active      *bool  `json:"active"`
}

type CreateOrderInput struct {
	CustomerName  string           `json:"customer_name"`
	Phone         string           `json:"phone"`
	Fulfillment   string           `json:"fulfillment"`
	Address       string           `json:"address"`
	Comment       string           `json:"comment"`
	PaymentMethod string           `json:"payment_method"`
	Items         []OrderItemInput `json:"items"`
}

type OrderItemInput struct {
	ProductID   int64  `json:"product_id"`
	VariantID   int64  `json:"variant_id"`
	Quantity    int    `json:"quantity"`
	Preparation string `json:"preparation"`
}

type CartItemInput struct {
	VariantID   int64  `json:"variant_id"`
	Quantity    int    `json:"quantity"`
	Preparation string `json:"preparation"`
}

type LoginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type SetupInput struct {
	Token       string `json:"token"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
}

type SettingsInput struct {
	SiteName     string `json:"site_name"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	DeliveryNote string `json:"delivery_note"`
	VK           string `json:"vk"`
}

type StaffInput struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	Role        string `json:"role"`
}

type StaffPatch struct {
	DisplayName *string `json:"display_name"`
	Password    string  `json:"password"`
	Role        string  `json:"role"`
	Active      *bool   `json:"active"`
}

type dashboardStats struct {
	ProductsTotal     int   `json:"products_total"`
	ProductsAvailable int   `json:"products_available"`
	OrdersTotal       int   `json:"orders_total"`
	OrdersNew         int   `json:"orders_new"`
	OrdersToday       int   `json:"orders_today"`
	CategoriesTotal   int   `json:"categories_total"`
	CompletedRevenue  int64 `json:"completed_revenue"`
	RevenueToday      int64 `json:"revenue_today"`
	AverageOrder      int64 `json:"average_order"`
}

const (
	StatusPendingConfirmation = "pending_confirmation"
	StatusAwaitingPayment     = "awaiting_payment"
	StatusConfirmed           = "confirmed"
	StatusPreparing           = "preparing"
	StatusReady               = "ready"
	StatusReadyForPickup      = "ready_for_pickup"
	StatusOutForDelivery      = "out_for_delivery"
	StatusCompleted           = "completed"
	StatusCancelled           = "cancelled"
)

const (
	OrderSourceAdmin   = "admin"
	OrderSourceWebsite = "website"
)

var allowedOrderStatuses = map[string]bool{
	StatusPendingConfirmation: true,
	StatusAwaitingPayment:     true,
	StatusConfirmed:           true,
	StatusPreparing:           true,
	StatusReady:               true,
	StatusReadyForPickup:      true,
	StatusOutForDelivery:      true,
	StatusCompleted:           true,
	StatusCancelled:           true,
}

func nowString() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05")
}
