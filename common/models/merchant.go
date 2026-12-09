package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

type Merchant struct {
	ID        int64          `json:"id" db:"id"`
	Alias     string         `json:"alias" db:"alias" validate:"required,max=128"`
	Config    MerchantConfig `json:"config" db:"config"`
	CreatedAt time.Time      `json:"created_at" db:"created_at"`
	UpdatedAt time.Time      `json:"updated_at" db:"updated_at"`
}

type MerchantConfig struct {
	Merchant   MerchantDetails `json:"merchant"`
	Banners    Banners         `json:"banners"`
	Pricing    Pricing         `json:"pricing"`
	Categories Categories      `json:"categories"`
	Products   []Product       `json:"products"`
	Items      []Item          `json:"items"`
	FAQ        []FaqEntry      `json:"faq"`
}

type FaqEntry struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type MerchantDetails struct {
	TerminalKey       string `json:"terminal_key"`
	TerminalPassword  string `json:"terminal_password"`
	TerminalPassword2 string `json:"terminal_password2"`
	Token             string `json:"token"`
	ReviewChatId      int64  `json:"review_chat_id"`
	Title             string `json:"title"`
	Description       string `json:"description"`
	PublicChannelUrl  string `json:"public_channel_url"`
	ReviewChannelUrl  string `json:"review_channel_url"`
	SupportGreeting   string `json:"support_greeting"`
}

type Banners map[string]*string
type Pricing map[string]*string

type Categories []Category

type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const (
	BannerMain       string = "main"
	BannerSupport    string = "support"
	BannerProfile    string = "profile"
	BannerFAQ        string = "faq"
	BannerFAQAnswer  string = "faq-answer"
	BannerCategories string = "categories"
	BannerPromoCode  string = "promo-code"
	BannerReview     string = "review"
)

var AllBannerLocations = []string{
	BannerMain, BannerSupport, BannerProfile, BannerFAQ,
	BannerFAQAnswer, BannerCategories, BannerPromoCode, BannerReview,
}

type Product struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	Category        string          `json:"category_id"`
	ItemDescription *string         `json:"item_description"`
	ItemWarning     *string         `json:"item_warning"`
	ItemGreeting    *string         `json:"item_greeting"`
	ItemAttributes  []ItemAttribute `json:"item_attributes"`
}

type Item struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Product     string          `json:"product_id"`
	Description *string         `json:"description"`
	Warning     *string         `json:"warning"`
	Greeting    *string         `json:"greeting"`
	Attributes  []ItemAttribute `json:"attributes"`
	Duration    *int64          `json:"duration"`
}

type ItemAttribute struct {
	ID    string             `json:"id"`
	Name  string             `json:"name"`
	Text  string             `json:"text"`
	Check ItemAttributeCheck `json:"check"`
}

type ItemAttributeCheck string

const (
	CheckNone  ItemAttributeCheck = "NONE"
	CheckEmail ItemAttributeCheck = "EMAIL"
)

var emailRegex = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

func (c ItemAttributeCheck) Validate(value string) bool {
	switch c {
	case CheckNone:
		return true
	case CheckEmail:
		return emailRegex.MatchString(value)
	default:
		return false
	}
}

func (c MerchantConfig) Value() (driver.Value, error) {
	return json.Marshal(c)
}

func (c *MerchantConfig) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	case nil:
		*c = MerchantConfig{}
		return nil
	default:
		return fmt.Errorf("MerchantConfig.Scan: unsupported type %T", src)
	}
	return json.Unmarshal(b, c)
}

func findByID[T any](list []T, id string, idOf func(T) string) *T {
	for i := range list {
		if idOf(list[i]) == id {
			return &list[i]
		}
	}
	return nil
}

func (b Banners) Get(id string) (string, error) {
	if v, ok := b[id]; ok && v != nil {
		return *v, nil
	}
	return "", fmt.Errorf("banner with location %q not defined", id)
}

func (c *MerchantConfig) Item(id string) *Item {
	return findByID(c.Items, id, func(i Item) string { return i.ID })
}

func (c *MerchantConfig) Product(id string) *Product {
	return findByID(c.Products, id, func(p Product) string { return p.ID })
}

func (c *MerchantConfig) RequiredItem(id string) (*Item, error) {
	if it := c.Item(id); it != nil {
		return it, nil
	}
	return nil, fmt.Errorf("товар %q не найден", id)
}

func (c *MerchantConfig) RequiredProduct(id string) (*Product, error) {
	if p := c.Product(id); p != nil {
		return p, nil
	}
	return nil, fmt.Errorf("продукт %q не найден", id)
}

func (c *MerchantConfig) ProductOfCategory(id string) *Product {
	for i := range c.Products {
		if c.Products[i].Category == id {
			return &c.Products[i]
		}
	}
	return nil
}

func (c *MerchantConfig) Category(id string) *Category {
	return findByID([]Category(c.Categories), id, func(x Category) string { return x.ID })
}

// ProductsByCategories returns products of the given categories in config order.
// An empty list means "no filter": all products are returned.
func (c *MerchantConfig) ProductsByCategories(ids []string) []Product {
	if len(ids) == 0 {
		return c.Products
	}

	want := toSet(ids)

	var out []Product
	for _, p := range c.Products {
		if _, ok := want[p.Category]; ok {
			out = append(out, p)
		}
	}
	return out
}

// ItemsByProducts returns items of the given products in config order.
// An empty list means "no filter": all items are returned.
func (c *MerchantConfig) ItemsByProducts(ids []string) []Item {
	if len(ids) == 0 {
		return c.Items
	}

	want := toSet(ids)

	var out []Item
	for _, it := range c.Items {
		if _, ok := want[it.Product]; ok {
			out = append(out, it)
		}
	}
	return out
}

// PricesOf returns item id -> price for the given items that have a price set.
func (c *MerchantConfig) PricesOf(items []Item) map[string]string {
	out := make(map[string]string, len(items))
	for _, it := range items {
		if v := c.Pricing[it.ID]; v != nil {
			out[it.ID] = *v
		}
	}
	return out
}

func toSet(ids []string) map[string]struct{} {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return set
}

func (c *MerchantConfig) ItemsByProduct(product string) []Item {
	var out []Item
	for _, it := range c.Items {
		if it.Product == product {
			out = append(out, it)
		}
	}
	return out
}

// Item-level value, falling back to the product's.
func (c *MerchantConfig) ItemDescription(id string) *string {
	it := c.Item(id)
	if it == nil {
		return nil
	}
	if it.Description != nil {
		return it.Description
	}
	if p := c.Product(it.Product); p != nil {
		return p.ItemDescription
	}
	return nil
}

func (c *MerchantConfig) ItemWarning(id string) *string {
	it := c.Item(id)
	if it == nil {
		return nil
	}
	if it.Warning != nil {
		return it.Warning
	}
	if p := c.Product(it.Product); p != nil {
		return p.ItemWarning
	}
	return nil
}

func (c *MerchantConfig) ItemGreeting(id string) *string {
	it := c.Item(id)
	if it == nil {
		return nil
	}
	if it.Greeting != nil {
		return it.Greeting
	}
	if p := c.Product(it.Product); p != nil {
		return p.ItemGreeting
	}
	return nil
}

// ResolvedItem returns a copy of the item where an unset description, warning
// and greeting fall back to the product's, and the product's attributes are
// appended unless the item defines an attribute with the same id.
func (c *MerchantConfig) ResolvedItem(id string) *Item {
	it := c.Item(id)
	if it == nil {
		return nil
	}

	out := *it

	p := c.Product(it.Product)
	if p == nil {
		return &out
	}

	if out.Description == nil {
		out.Description = p.ItemDescription
	}
	if out.Warning == nil {
		out.Warning = p.ItemWarning
	}
	if out.Greeting == nil {
		out.Greeting = p.ItemGreeting
	}

	if len(p.ItemAttributes) > 0 {
		have := make(map[string]struct{}, len(it.Attributes))
		attrs := make([]ItemAttribute, 0, len(it.Attributes)+len(p.ItemAttributes))
		for _, a := range it.Attributes {
			have[a.ID] = struct{}{}
			attrs = append(attrs, a)
		}
		for _, a := range p.ItemAttributes {
			if _, ok := have[a.ID]; !ok {
				attrs = append(attrs, a)
			}
		}
		out.Attributes = attrs
	}

	return &out
}

func (c *MerchantConfig) ItemAttribute(id, item string) *ItemAttribute {
	it := c.Item(item)
	if it == nil {
		return nil
	}
	idOf := func(a ItemAttribute) string { return a.ID }
	if a := findByID(it.Attributes, id, idOf); a != nil {
		return a
	}
	if p := c.Product(it.Product); p != nil {
		return findByID(p.ItemAttributes, id, idOf)
	}
	return nil
}

func (c *MerchantConfig) BannerForItem(item string) (*string, error) {
	itemCfg, err := c.RequiredItem(item)
	if err != nil {
		return nil, err
	}
	product, err := c.RequiredProduct(itemCfg.Product)
	if err != nil {
		return nil, err
	}
	if v := c.Banners[itemCfg.ID]; v != nil {
		return v, nil
	}
	return c.Banners[product.ID], nil
}

func (m *Merchant) GetDto() Merchant {
	newMerchant := *m

	d := &newMerchant.Config.Merchant
	d.TerminalKey = ""
	d.TerminalPassword = ""
	d.TerminalPassword2 = ""
	d.Token = ""
	d.ReviewChatId = 0

	return newMerchant
}

var ErrNotFound = errors.New("not found")
