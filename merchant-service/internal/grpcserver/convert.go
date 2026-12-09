package grpcserver

import (
	"fmt"

	"common/models"
	pb "common/proto/merchant"
)

func toModelConfig(c *pb.MerchantConfig) (models.MerchantConfig, error) {
	products, err := mapSliceErr(c.GetProducts(), toModelProduct)
	if err != nil {
		return models.MerchantConfig{}, fmt.Errorf("products: %w", err)
	}

	items, err := mapSliceErr(c.GetItems(), toModelItem)
	if err != nil {
		return models.MerchantConfig{}, fmt.Errorf("items: %w", err)
	}

	return models.MerchantConfig{
		Merchant: toModelDetails(c.GetMerchant()),
		Banners:  toModelStringMap(c.GetBanners()),
		Pricing:  toModelStringMap(c.GetPricing()),
		Categories: mapSlice(c.GetCategories(), func(x *pb.Category) models.Category {
			return models.Category{ID: x.GetId(), Name: x.GetName()}
		}),
		Products: products,
		Items:    items,
		FAQ: mapSlice(c.GetFaq(), func(x *pb.FaqEntry) models.FaqEntry {
			return models.FaqEntry{Question: x.GetQuestion(), Answer: x.GetAnswer()}
		}),
	}, nil
}

func toModelDetails(d *pb.MerchantDetails) models.MerchantDetails {
	return models.MerchantDetails{
		TerminalKey:       d.GetTerminalKey(),
		TerminalPassword:  d.GetTerminalPassword(),
		TerminalPassword2: d.GetTerminalPassword2(),
		Token:             d.GetToken(),
		ReviewChatId:      d.GetReviewChatId(),
		Title:             d.GetTitle(),
		Description:       d.GetDescription(),
		PublicChannelUrl:  d.GetPublicChannelUrl(),
		ReviewChannelUrl:  d.GetReviewChannelUrl(),
		SupportGreeting:   d.GetSupportGreeting(),
	}
}

func toModelProduct(p *pb.Product) (models.Product, error) {
	attrs, err := mapSliceErr(p.GetItemAttributes(), toModelAttribute)
	if err != nil {
		return models.Product{}, fmt.Errorf("product %q: %w", p.GetId(), err)
	}

	return models.Product{
		ID:              p.GetId(),
		Title:           p.GetTitle(),
		Description:     p.GetDescription(),
		Category:        p.GetCategoryId(),
		ItemDescription: p.ItemDescription,
		ItemWarning:     p.ItemWarning,
		ItemGreeting:    p.ItemGreeting,
		ItemAttributes:  attrs,
	}, nil
}

func toModelItem(i *pb.Item) (models.Item, error) {
	attrs, err := mapSliceErr(i.GetAttributes(), toModelAttribute)
	if err != nil {
		return models.Item{}, fmt.Errorf("item %q: %w", i.GetId(), err)
	}

	return models.Item{
		ID:          i.GetId(),
		Title:       i.GetTitle(),
		Product:     i.GetProductId(),
		Description: i.Description,
		Warning:     i.Warning,
		Greeting:    i.Greeting,
		Attributes:  attrs,
		Duration:    i.Duration,
	}, nil
}

func toModelAttribute(a *pb.ItemAttribute) (models.ItemAttribute, error) {
	check, err := toModelCheck(a.GetCheck())
	if err != nil {
		return models.ItemAttribute{}, fmt.Errorf("attribute %q: %w", a.GetId(), err)
	}

	return models.ItemAttribute{
		ID:    a.GetId(),
		Name:  a.GetName(),
		Text:  a.GetText(),
		Check: check,
	}, nil
}

func toModelCheck(c pb.ItemAttributeCheck) (models.ItemAttributeCheck, error) {
	switch c {
	case pb.ItemAttributeCheck_ITEM_ATTRIBUTE_CHECK_UNSPECIFIED,
		pb.ItemAttributeCheck_ITEM_ATTRIBUTE_CHECK_NONE:
		return models.CheckNone, nil
	case pb.ItemAttributeCheck_ITEM_ATTRIBUTE_CHECK_EMAIL:
		return models.CheckEmail, nil
	default:
		return "", fmt.Errorf("unknown check %v", c)
	}
}

func toModelStringMap(in map[string]string) map[string]*string {
	out := make(map[string]*string, len(in))
	for k, v := range in {
		s := v
		out[k] = &s
	}
	return out
}

func fromModelConfig(c models.MerchantConfig) *pb.MerchantConfig {
	d := c.Merchant

	return &pb.MerchantConfig{
		Merchant: &pb.MerchantDetails{
			TerminalKey:       d.TerminalKey,
			TerminalPassword:  d.TerminalPassword,
			TerminalPassword2: d.TerminalPassword2,
			Token:             d.Token,
			ReviewChatId:      d.ReviewChatId,
			Title:             d.Title,
			Description:       d.Description,
			PublicChannelUrl:  d.PublicChannelUrl,
			ReviewChannelUrl:  d.ReviewChannelUrl,
			SupportGreeting:   d.SupportGreeting,
		},
		Banners:    fromModelStringMap(c.Banners),
		Pricing:    fromModelStringMap(c.Pricing),
		Categories: mapSlice(c.Categories, fromModelCategory),
		Products:   mapSlice(c.Products, fromModelProduct),
		Items:      mapSlice(c.Items, fromModelItem),
		Faq: mapSlice(c.FAQ, func(x models.FaqEntry) *pb.FaqEntry {
			return &pb.FaqEntry{Question: x.Question, Answer: x.Answer}
		}),
	}
}

func fromModelCategory(c models.Category) *pb.Category {
	return &pb.Category{Id: c.ID, Name: c.Name}
}

func fromModelProduct(p models.Product) *pb.Product {
	return &pb.Product{
		Id:              p.ID,
		Title:           p.Title,
		Description:     p.Description,
		CategoryId:      p.Category,
		ItemDescription: p.ItemDescription,
		ItemWarning:     p.ItemWarning,
		ItemGreeting:    p.ItemGreeting,
		ItemAttributes:  mapSlice(p.ItemAttributes, fromModelAttribute),
	}
}

func fromModelItem(i models.Item) *pb.Item {
	return &pb.Item{
		Id:          i.ID,
		Title:       i.Title,
		ProductId:   i.Product,
		Description: i.Description,
		Warning:     i.Warning,
		Greeting:    i.Greeting,
		Attributes:  mapSlice(i.Attributes, fromModelAttribute),
		Duration:    i.Duration,
	}
}

func fromModelAttribute(a models.ItemAttribute) *pb.ItemAttribute {
	return &pb.ItemAttribute{
		Id:    a.ID,
		Name:  a.Name,
		Text:  a.Text,
		Check: fromModelCheck(a.Check),
	}
}

func fromModelCheck(c models.ItemAttributeCheck) pb.ItemAttributeCheck {
	if c == models.CheckEmail {
		return pb.ItemAttributeCheck_ITEM_ATTRIBUTE_CHECK_EMAIL
	}
	return pb.ItemAttributeCheck_ITEM_ATTRIBUTE_CHECK_NONE
}

func fromModelStringMap(in map[string]*string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if v != nil {
			out[k] = *v
		}
	}
	return out
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func mapSliceErr[T, U any](in []T, f func(T) (U, error)) ([]U, error) {
	out := make([]U, len(in))
	for i, v := range in {
		u, err := f(v)
		if err != nil {
			return nil, err
		}
		out[i] = u
	}
	return out, nil
}
