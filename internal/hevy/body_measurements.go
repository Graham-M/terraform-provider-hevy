package hevy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

// BodyMeasurement is one body measurement entry. Every value is optional
// (nil = null in Hevy). The units of the last eight fields are not stated by
// the API document.
type BodyMeasurement struct {
	Date                                       string // YYYY-MM-DD
	WeightKg, LeanMassKg, FatPercent           *float64
	NeckCm, ShoulderCm, ChestCm                *float64
	LeftBicepCm, RightBicepCm                  *float64
	LeftForearmCm, RightForearmCm              *float64
	Abdomen, Waist, Hips                       *float64
	LeftThigh, RightThigh, LeftCalf, RightCalf *float64
	PictureURL                                 string // read-only
}

// wireMeasurement is the JSON shape. No omitempty on the values: a PUT
// overwrites every field, so a nil value must be sent as an explicit null.
type wireMeasurement struct {
	Date           string   `json:"date,omitempty"`
	WeightKg       *float64 `json:"weight_kg"`
	LeanMassKg     *float64 `json:"lean_mass_kg"`
	FatPercent     *float64 `json:"fat_percent"`
	NeckCm         *float64 `json:"neck_cm"`
	ShoulderCm     *float64 `json:"shoulder_cm"`
	ChestCm        *float64 `json:"chest_cm"`
	LeftBicepCm    *float64 `json:"left_bicep_cm"`
	RightBicepCm   *float64 `json:"right_bicep_cm"`
	LeftForearmCm  *float64 `json:"left_forearm_cm"`
	RightForearmCm *float64 `json:"right_forearm_cm"`
	Abdomen        *float64 `json:"abdomen"`
	Waist          *float64 `json:"waist"`
	Hips           *float64 `json:"hips"`
	LeftThigh      *float64 `json:"left_thigh"`
	RightThigh     *float64 `json:"right_thigh"`
	LeftCalf       *float64 `json:"left_calf"`
	RightCalf      *float64 `json:"right_calf"`
	PictureURL     *string  `json:"picture_url,omitempty"`
}

func (m BodyMeasurement) wire(withDate bool) wireMeasurement {
	w := wireMeasurement{
		WeightKg: m.WeightKg, LeanMassKg: m.LeanMassKg, FatPercent: m.FatPercent, NeckCm: m.NeckCm,
		ShoulderCm: m.ShoulderCm, ChestCm: m.ChestCm, LeftBicepCm: m.LeftBicepCm, RightBicepCm: m.RightBicepCm,
		LeftForearmCm: m.LeftForearmCm, RightForearmCm: m.RightForearmCm, Abdomen: m.Abdomen, Waist: m.Waist,
		Hips: m.Hips, LeftThigh: m.LeftThigh, RightThigh: m.RightThigh, LeftCalf: m.LeftCalf, RightCalf: m.RightCalf,
	}
	if withDate {
		w.Date = m.Date
	}
	return w
}

func (w wireMeasurement) convert() BodyMeasurement {
	return BodyMeasurement{
		Date: w.Date, WeightKg: w.WeightKg, LeanMassKg: w.LeanMassKg, FatPercent: w.FatPercent, NeckCm: w.NeckCm,
		ShoulderCm: w.ShoulderCm, ChestCm: w.ChestCm, LeftBicepCm: w.LeftBicepCm, RightBicepCm: w.RightBicepCm,
		LeftForearmCm: w.LeftForearmCm, RightForearmCm: w.RightForearmCm, Abdomen: w.Abdomen, Waist: w.Waist,
		Hips: w.Hips, LeftThigh: w.LeftThigh, RightThigh: w.RightThigh, LeftCalf: w.LeftCalf, RightCalf: w.RightCalf,
		PictureURL: deref(w.PictureURL),
	}
}

func parseMeasurementDate(op, date string) (openapi_types.Date, error) {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return openapi_types.Date{}, fmt.Errorf("hevy: %s: date %q is not YYYY-MM-DD", op, date)
	}
	return openapi_types.Date{Time: t}, nil
}

// readCall wraps a generated raw call: readCall(op)(c.api.Something(...)) reads
// the whole response body and closes it.
func readCall(op string) func(*http.Response, error) (*http.Response, []byte, error) {
	return func(resp *http.Response, err error) (*http.Response, []byte, error) {
		return readAll(op, resp, err)
	}
}

func readAll(op string, resp *http.Response, err error) (*http.Response, []byte, error) {
	if err != nil {
		return nil, nil, fmt.Errorf("hevy: %s: %w", op, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("hevy: %s: reading response: %w", op, err)
	}
	return resp, body, nil
}

// CreateBodyMeasurement calls POST /v1/body_measurements (201, empty body).
// A measurement already existing for the date is a 409 APIError.
func (c *Client) CreateBodyMeasurement(ctx context.Context, m BodyMeasurement) error {
	if _, err := parseMeasurementDate("create body measurement", m.Date); err != nil {
		return err
	}
	resp, body, err := readCall("create body measurement")(c.api.PostV1BodyMeasurementsWithBody(ctx, "application/json", marshalBody(m.wire(true))))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return apiError(resp, body)
	}
	return nil
}

// GetBodyMeasurement calls GET /v1/body_measurements/{date}. A 404 satisfies
// errors.Is(err, ErrNotFound).
func (c *Client) GetBodyMeasurement(ctx context.Context, date string) (*BodyMeasurement, error) {
	d, err := parseMeasurementDate("get body measurement", date)
	if err != nil {
		return nil, err
	}
	resp, body, err := readCall("get body measurement")(c.api.GetV1BodyMeasurementsDate(ctx, d))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp, body)
	}
	var w wireMeasurement
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("hevy: get body measurement: bad response: %w", err)
	}
	m := w.convert()
	if m.Date == "" {
		m.Date = date
	}
	return &m, nil
}

// UpdateBodyMeasurement calls PUT /v1/body_measurements/{date}. Hevy
// overwrites every field (omitted ones become null), so the whole entry is
// always sent. A 404 satisfies errors.Is(err, ErrNotFound).
func (c *Client) UpdateBodyMeasurement(ctx context.Context, m BodyMeasurement) error {
	d, err := parseMeasurementDate("update body measurement", m.Date)
	if err != nil {
		return err
	}
	resp, body, err := readCall("update body measurement")(c.api.PutV1BodyMeasurementsDateWithBody(ctx, d, "application/json", marshalBody(m.wire(false))))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return apiError(resp, body)
	}
	return nil
}
