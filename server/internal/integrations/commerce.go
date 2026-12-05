package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CommerceLine is one imported order line.
type CommerceLine struct {
	Name     string
	SKU      string
	Quantity int
	Price    string
}

// CommerceAddress is a provider shipping address.
type CommerceAddress struct {
	Name     string
	Line1    string
	City     string
	State    string
	Postcode string
	Country  string
	Phone    string
}

// CommerceOrder is the provider-neutral imported order.
type CommerceOrder struct {
	ExternalID   string
	Number       string
	CreatedAt    time.Time
	Email        string
	Phone        string
	CustomerName string
	Currency     string
	Subtotal     string
	Tax          string
	Total        string
	Lines        []CommerceLine
	Address      CommerceAddress
}

func commerceBaseURL(config map[string]any, key, fallback string) string {
	if base := strings.TrimRight(configString(config, key), "/"); base != "" {
		return base
	}
	return fallback
}

func commerceGet(ctx context.Context, endpoint, user, password, token string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("X-Shopify-Access-Token", token)
	}
	if user != "" || password != "" {
		req.SetBasicAuth(user, password)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("commerce provider returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

// FetchShopifyOrders lists orders created since a timestamp.
func FetchShopifyOrders(ctx context.Context, config map[string]any, since time.Time, limit int) ([]CommerceOrder, error) {
	if limit <= 0 || limit > 250 {
		limit = 250
	}
	base := commerceBaseURL(config, "base_url", "")
	if base == "" {
		domain := strings.TrimSuffix(configString(config, "shop_domain"), "/")
		if domain == "" {
			return nil, fmt.Errorf("shopify shop domain is required")
		}
		base = "https://" + domain
	}
	query := url.Values{
		"status":         {"any"},
		"created_at_min": {since.UTC().Format(time.RFC3339)},
		"limit":          {fmt.Sprint(limit)},
	}
	body, err := commerceGet(ctx, base+"/admin/api/2024-10/orders.json?"+query.Encode(),
		"", "", configString(config, "access_token"))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Orders []struct {
			ID       any    `json:"id"`
			Name     string `json:"name"`
			Created  string `json:"created_at"`
			Email    string `json:"email"`
			Contact  string `json:"contact_email"`
			Currency string `json:"currency"`
			Subtotal string `json:"subtotal_price"`
			Tax      string `json:"total_tax"`
			Total    string `json:"total_price"`
			Phone    string `json:"phone"`
			Customer struct {
				First string `json:"first_name"`
				Last  string `json:"last_name"`
			} `json:"customer"`
			Shipping struct {
				Name     string `json:"name"`
				Line1    string `json:"address1"`
				City     string `json:"city"`
				Province string `json:"province"`
				Zip      string `json:"zip"`
				Country  string `json:"country"`
				Phone    string `json:"phone"`
			} `json:"shipping_address"`
			LineItems []struct {
				Title    string `json:"title"`
				SKU      string `json:"sku"`
				Quantity int    `json:"quantity"`
				Price    string `json:"price"`
			} `json:"line_items"`
		} `json:"orders"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]CommerceOrder, 0, len(parsed.Orders))
	for _, order := range parsed.Orders {
		created, _ := time.Parse(time.RFC3339, order.Created)
		phone := order.Shipping.Phone
		if phone == "" {
			phone = order.Phone
		}
		name := strings.TrimSpace(order.Customer.First + " " + order.Customer.Last)
		if name == "" {
			name = order.Shipping.Name
		}
		email := order.Email
		if email == "" {
			email = order.Contact
		}
		lines := make([]CommerceLine, 0, len(order.LineItems))
		for _, line := range order.LineItems {
			lines = append(lines, CommerceLine{Name: line.Title, SKU: line.SKU,
				Quantity: line.Quantity, Price: line.Price})
		}
		out = append(out, CommerceOrder{
			ExternalID: fmt.Sprint(order.ID), Number: order.Name, CreatedAt: created,
			Email: email, Phone: phone, CustomerName: name, Currency: order.Currency,
			Subtotal: order.Subtotal, Tax: order.Tax, Total: order.Total, Lines: lines,
			Address: CommerceAddress{Name: order.Shipping.Name, Line1: order.Shipping.Line1,
				City: order.Shipping.City, State: order.Shipping.Province,
				Postcode: order.Shipping.Zip, Country: order.Shipping.Country, Phone: phone},
		})
	}
	return out, nil
}

// FetchWooCommerceOrders lists orders created since a timestamp.
func FetchWooCommerceOrders(ctx context.Context, config map[string]any, since time.Time, limit int) ([]CommerceOrder, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	base := commerceBaseURL(config, "base_url", strings.TrimSuffix(configString(config, "store_url"), "/"))
	if base == "" {
		return nil, fmt.Errorf("woocommerce store URL is required")
	}
	query := url.Values{
		"per_page": {fmt.Sprint(limit)},
		"after":    {since.UTC().Format(time.RFC3339)},
		"status":   {"any"},
		"order":    {"asc"},
		"orderby":  {"date"},
	}
	body, err := commerceGet(ctx, base+"/wp-json/wc/v3/orders?"+query.Encode(),
		configString(config, "consumer_key"), configString(config, "consumer_secret"), "")
	if err != nil {
		return nil, err
	}
	var orders []struct {
		ID       int    `json:"id"`
		Number   string `json:"number"`
		Created  string `json:"date_created_gmt"`
		Currency string `json:"currency"`
		Total    string `json:"total"`
		Subtotal string `json:"subtotal"`
		Tax      string `json:"total_tax"`
		Billing  struct {
			First   string `json:"first_name"`
			Last    string `json:"last_name"`
			Email   string `json:"email"`
			Phone   string `json:"phone"`
			Line1   string `json:"address_1"`
			City    string `json:"city"`
			State   string `json:"state"`
			Zip     string `json:"postcode"`
			Country string `json:"country"`
		} `json:"billing"`
		Shipping struct {
			First   string `json:"first_name"`
			Last    string `json:"last_name"`
			Line1   string `json:"address_1"`
			City    string `json:"city"`
			State   string `json:"state"`
			Zip     string `json:"postcode"`
			Country string `json:"country"`
		} `json:"shipping"`
		LineItems []struct {
			Name     string `json:"name"`
			SKU      string `json:"sku"`
			Quantity int    `json:"quantity"`
			Price    any    `json:"price"`
		} `json:"line_items"`
	}
	if err := json.Unmarshal(body, &orders); err != nil {
		return nil, err
	}
	out := make([]CommerceOrder, 0, len(orders))
	for _, order := range orders {
		created, _ := time.Parse("2006-01-02T15:04:05", order.Created)
		if created.IsZero() {
			created, _ = time.Parse(time.RFC3339, order.Created)
		}
		name := strings.TrimSpace(order.Billing.First + " " + order.Billing.Last)
		if name == "" {
			name = strings.TrimSpace(order.Shipping.First + " " + order.Shipping.Last)
		}
		lines := make([]CommerceLine, 0, len(order.LineItems))
		for _, line := range order.LineItems {
			lines = append(lines, CommerceLine{Name: line.Name, SKU: line.SKU,
				Quantity: line.Quantity, Price: fmt.Sprint(line.Price)})
		}
		address := order.Shipping
		if address.Line1 == "" {
			address.First, address.Last = order.Billing.First, order.Billing.Last
			address.Line1, address.City, address.State = order.Billing.Line1, order.Billing.City, order.Billing.State
			address.Zip, address.Country = order.Billing.Zip, order.Billing.Country
		}
		out = append(out, CommerceOrder{
			ExternalID: fmt.Sprint(order.ID), Number: order.Number, CreatedAt: created,
			Email: order.Billing.Email, Phone: order.Billing.Phone, CustomerName: name,
			Currency: order.Currency, Subtotal: order.Subtotal, Tax: order.Tax, Total: order.Total,
			Lines: lines, Address: CommerceAddress{Name: strings.TrimSpace(address.First + " " + address.Last),
				Line1: address.Line1, City: address.City, State: address.State,
				Postcode: address.Zip, Country: address.Country, Phone: order.Billing.Phone},
		})
	}
	return out, nil
}
