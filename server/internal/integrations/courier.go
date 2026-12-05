package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CourierItem describes one parcel line for booking.
type CourierItem struct {
	Name  string `json:"name"`
	SKU   string `json:"sku"`
	Units int    `json:"units"`
	Price string `json:"price"`
}

// CourierShipment is the provider-neutral booking payload.
type CourierShipment struct {
	OrderNumber    string        `json:"order_number"`
	OrderDate      string        `json:"order_date"`
	CustomerName   string        `json:"customer_name"`
	Address        string        `json:"address"`
	City           string        `json:"city"`
	State          string        `json:"state"`
	Pincode        string        `json:"pincode"`
	Phone          string        `json:"phone"`
	Items          []CourierItem `json:"items"`
	DeclaredValue  string        `json:"declared_value"`
	Weight         string        `json:"weight"`
	TrackingNumber string        `json:"tracking_number,omitempty"`
}

// CourierBooking is the result of a provider booking call.
type CourierBooking struct {
	TrackingNumber string `json:"tracking_number"`
	Carrier        string `json:"carrier"`
	ProviderRef    string `json:"provider_ref"`
	Status         string `json:"status"`
}

// CourierTrackingEvent is one normalised tracking scan.
type CourierTrackingEvent struct {
	Status     string
	Location   string
	Note       string
	OccurredAt time.Time
}

func courierBaseURL(config map[string]any, fallback string) string {
	if base := strings.TrimRight(configString(config, "base_url"), "/"); base != "" {
		return base
	}
	return fallback
}

func courierPost(ctx context.Context, endpoint, authHeader, token string, payload any) ([]byte, error) {
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if authHeader != "" && token != "" {
		req.Header.Set(authHeader, token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("courier returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return respBody, nil
}

// BookShipment books a parcel with the configured courier provider.
func BookShipment(ctx context.Context, provider string, config map[string]any, shipment CourierShipment) (CourierBooking, error) {
	switch provider {
	case "shiprocket":
		return bookShiprocket(ctx, config, shipment)
	case "delhivery":
		return bookDelhivery(ctx, config, shipment)
	default:
		return bookGenericCourier(ctx, config, shipment)
	}
}

func bookShiprocket(ctx context.Context, config map[string]any, shipment CourierShipment) (CourierBooking, error) {
	items := make([]map[string]any, 0, len(shipment.Items))
	for _, item := range shipment.Items {
		items = append(items, map[string]any{"name": item.Name, "sku": item.SKU,
			"units": item.Units, "selling_price": item.Price})
	}
	payload := map[string]any{
		"order_id":              shipment.OrderNumber,
		"order_date":            shipment.OrderDate,
		"pickup_location":       configString(config, "pickup_location"),
		"billing_customer_name": shipment.CustomerName,
		"billing_address":       shipment.Address,
		"billing_city":          shipment.City,
		"billing_state":         shipment.State,
		"billing_pincode":       shipment.Pincode,
		"billing_country":       "India",
		"billing_phone":         shipment.Phone,
		"shipping_is_billing":   true,
		"order_items":           items,
		"payment_method":        "Prepaid",
		"sub_total":             shipment.DeclaredValue,
		"weight":                shipment.Weight,
	}
	body, err := courierPost(ctx, courierBaseURL(config, "https://apiv2.shiprocket.in")+"/v1/external/orders/create/adhoc",
		"Authorization", "Bearer "+configString(config, "token"), payload)
	if err != nil {
		return CourierBooking{}, err
	}
	var parsed struct {
		ShipmentID  any    `json:"shipment_id"`
		AWB         string `json:"awb_code"`
		CourierName string `json:"courier_name"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return CourierBooking{}, err
	}
	if parsed.AWB == "" {
		return CourierBooking{}, fmt.Errorf("shiprocket did not return an AWB")
	}
	return CourierBooking{TrackingNumber: parsed.AWB, Carrier: parsed.CourierName,
		ProviderRef: fmt.Sprint(parsed.ShipmentID), Status: "in_transit"}, nil
}

func bookDelhivery(ctx context.Context, config map[string]any, shipment CourierShipment) (CourierBooking, error) {
	payload := map[string]any{
		"format": "json",
		"data": map[string]any{
			"pickup_location": map[string]string{"name": configString(config, "pickup_location")},
			"shipments": []map[string]any{{
				"name": shipment.CustomerName, "add": shipment.Address, "city": shipment.City,
				"state": shipment.State, "pin": shipment.Pincode, "country": "India",
				"phone": shipment.Phone, "order": shipment.OrderNumber, "payment_mode": "Prepaid",
				"products_desc": "Shipment " + shipment.OrderNumber, "cod_amount": "0",
				"total_amount": shipment.DeclaredValue, "weight": shipment.Weight,
			}},
		},
	}
	body, err := courierPost(ctx, courierBaseURL(config, "https://track.delhivery.com")+"/cmu/create.json",
		"Authorization", "Token "+configString(config, "token"), payload)
	if err != nil {
		return CourierBooking{}, err
	}
	var parsed struct {
		Success  bool `json:"success"`
		Packages []struct {
			Waybill string `json:"waybill"`
			Status  string `json:"status"`
			RefNum  string `json:"refnum"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return CourierBooking{}, err
	}
	if len(parsed.Packages) == 0 || parsed.Packages[0].Waybill == "" {
		return CourierBooking{}, fmt.Errorf("delhivery did not return a waybill")
	}
	pkg := parsed.Packages[0]
	return CourierBooking{TrackingNumber: pkg.Waybill, Carrier: "Delhivery",
		ProviderRef: pkg.RefNum, Status: "in_transit"}, nil
}

func bookGenericCourier(ctx context.Context, config map[string]any, shipment CourierShipment) (CourierBooking, error) {
	endpoint := configString(config, "book_url")
	if endpoint == "" {
		endpoint = courierBaseURL(config, "") + "/shipments"
	}
	body, err := courierPost(ctx, endpoint, "Authorization", "Bearer "+configString(config, "token"), shipment)
	if err != nil {
		return CourierBooking{}, err
	}
	var parsed struct {
		TrackingNumber string `json:"tracking_number"`
		AWB            string `json:"awb"`
		Carrier        string `json:"carrier"`
		CourierName    string `json:"courier_name"`
		ID             any    `json:"id"`
		Status         string `json:"status"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return CourierBooking{}, err
	}
	tracking := parsed.TrackingNumber
	if tracking == "" {
		tracking = parsed.AWB
	}
	if tracking == "" {
		return CourierBooking{}, fmt.Errorf("courier did not return a tracking number")
	}
	carrier := parsed.Carrier
	if carrier == "" {
		carrier = parsed.CourierName
	}
	if carrier == "" {
		carrier = "Courier"
	}
	status := parsed.Status
	if status == "" {
		status = "in_transit"
	}
	return CourierBooking{TrackingNumber: tracking, Carrier: carrier,
		ProviderRef: fmt.Sprint(parsed.ID), Status: status}, nil
}

// TrackShipment returns normalised scans for a tracking number.
func TrackShipment(ctx context.Context, provider string, config map[string]any, trackingNumber string) ([]CourierTrackingEvent, error) {
	switch provider {
	case "shiprocket":
		return trackShiprocket(ctx, config, trackingNumber)
	case "delhivery":
		return trackDelhivery(ctx, config, trackingNumber)
	default:
		return trackGenericCourier(ctx, config, trackingNumber)
	}
}

func courierGet(ctx context.Context, endpoint, authHeader, token string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Accept", "application/json")
	if authHeader != "" && token != "" {
		req.Header.Set(authHeader, token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("courier tracking returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func trackShiprocket(ctx context.Context, config map[string]any, trackingNumber string) ([]CourierTrackingEvent, error) {
	body, err := courierGet(ctx, courierBaseURL(config, "https://apiv2.shiprocket.in")+
		"/v1/external/courier/track/awb/"+url.PathEscape(trackingNumber),
		"Authorization", "Bearer "+configString(config, "token"))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		TrackingData struct {
			Track []struct {
				CurrentStatus string `json:"current_status"`
				Activity      string `json:"activity"`
				Location      string `json:"location"`
				Date          string `json:"date"`
			} `json:"shipment_track"`
			TrackActivities []struct {
				Activity string `json:"activity"`
				Location string `json:"location"`
				Date     string `json:"date"`
			} `json:"shipment_track_activities"`
		} `json:"tracking_data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := []CourierTrackingEvent{}
	for _, activity := range parsed.TrackingData.TrackActivities {
		out = append(out, CourierTrackingEvent{Status: NormalizeCourierStatus(activity.Activity),
			Location: activity.Location, Note: activity.Activity, OccurredAt: parseCourierTime(activity.Date)})
	}
	for _, track := range parsed.TrackingData.Track {
		out = append(out, CourierTrackingEvent{Status: NormalizeCourierStatus(track.CurrentStatus),
			Location: track.Location, Note: track.Activity, OccurredAt: parseCourierTime(track.Date)})
	}
	return out, nil
}

func trackDelhivery(ctx context.Context, config map[string]any, trackingNumber string) ([]CourierTrackingEvent, error) {
	body, err := courierGet(ctx, courierBaseURL(config, "https://track.delhivery.com")+
		"/api/v1/packages/json/?waybill="+url.QueryEscape(trackingNumber)+"&token="+
		url.QueryEscape(configString(config, "token")), "", "")
	if err != nil {
		return nil, err
	}
	var parsed struct {
		ShipmentData []struct {
			Shipment struct {
				Status struct {
					Status string `json:"Status"`
				} `json:"Status"`
				Scans []struct {
					ScanDetail struct {
						Scan            string `json:"Scan"`
						ScanDateTime    string `json:"ScanDateTime"`
						ScannedLocation string `json:"ScannedLocation"`
					} `json:"ScanDetail"`
				} `json:"Scans"`
			} `json:"Shipment"`
		} `json:"ShipmentData"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := []CourierTrackingEvent{}
	for _, shipment := range parsed.ShipmentData {
		for _, scan := range shipment.Shipment.Scans {
			out = append(out, CourierTrackingEvent{Status: NormalizeCourierStatus(scan.ScanDetail.Scan),
				Location: scan.ScanDetail.ScannedLocation, Note: scan.ScanDetail.Scan,
				OccurredAt: parseCourierTime(scan.ScanDetail.ScanDateTime)})
		}
		if len(out) == 0 && shipment.Shipment.Status.Status != "" {
			out = append(out, CourierTrackingEvent{Status: NormalizeCourierStatus(shipment.Shipment.Status.Status),
				Note: shipment.Shipment.Status.Status, OccurredAt: time.Now()})
		}
	}
	return out, nil
}

func trackGenericCourier(ctx context.Context, config map[string]any, trackingNumber string) ([]CourierTrackingEvent, error) {
	endpoint := configString(config, "track_url")
	if endpoint == "" {
		endpoint = courierBaseURL(config, "") + "/track/" + url.PathEscape(trackingNumber)
	} else {
		endpoint = strings.ReplaceAll(endpoint, "{tracking_number}", url.PathEscape(trackingNumber))
	}
	body, err := courierGet(ctx, endpoint, "Authorization", "Bearer "+configString(config, "token"))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Status string `json:"status"`
		Events []struct {
			Status     string `json:"status"`
			Location   string `json:"location"`
			Note       string `json:"note"`
			OccurredAt string `json:"occurred_at"`
			Date       string `json:"date"`
		} `json:"events"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := []CourierTrackingEvent{}
	for _, event := range parsed.Events {
		when := event.OccurredAt
		if when == "" {
			when = event.Date
		}
		out = append(out, CourierTrackingEvent{Status: NormalizeCourierStatus(event.Status),
			Location: event.Location, Note: event.Note, OccurredAt: parseCourierTime(when)})
	}
	if len(out) == 0 && parsed.Status != "" {
		out = append(out, CourierTrackingEvent{Status: NormalizeCourierStatus(parsed.Status),
			Note: parsed.Status, OccurredAt: time.Now()})
	}
	return out, nil
}

func parseCourierTime(value string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}
	return time.Now()
}

func NormalizeCourierStatus(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.NewReplacer("_", " ", "-", " ").Replace(value)
	switch {
	case strings.Contains(value, "out for delivery"), strings.Contains(value, "outfordelivery"):
		return "out_for_delivery"
	case strings.Contains(value, "delivered"):
		return "delivered"
	case strings.Contains(value, "exception"), strings.Contains(value, "failed"),
		strings.Contains(value, "rto"), strings.Contains(value, "undelivered"), strings.Contains(value, "cancel"):
		return "exception"
	case strings.Contains(value, "transit"), strings.Contains(value, "picked"),
		strings.Contains(value, "dispatched"), strings.Contains(value, "shipped"):
		return "in_transit"
	default:
		return "in_transit"
	}
}
