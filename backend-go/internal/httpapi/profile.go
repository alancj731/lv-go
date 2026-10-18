package httpapi

import (
	"net/http"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgtype"
)

type profileInput struct {
	LegalFirstName    string     `json:"legal_first_name"`
	LegalMiddleName   string     `json:"legal_middle_name"`
	LegalLastName     string     `json:"legal_last_name"`
	PreferredName     string     `json:"preferred_name"`
	DateOfBirth       *time.Time `json:"date_of_birth"`
	PersonalPhoneE164 string     `json:"personal_phone_e164"`
	PreferredLanguage string     `json:"preferred_language"`
	Timezone          string     `json:"timezone"`
}
type addressInput struct {
	Label            string   `json:"label"`
	AddressLine1     string   `json:"address_line1"`
	AddressLine2     string   `json:"address_line2"`
	Locality         string   `json:"locality"`
	Region           string   `json:"region"`
	PostalCode       string   `json:"postal_code"`
	CountryCode      string   `json:"country_code"`
	FormattedAddress string   `json:"formatted_address"`
	Latitude         *float64 `json:"latitude"`
	Longitude        *float64 `json:"longitude"`
	IsDefault        bool     `json:"is_default"`
}
type callerProfileInput struct {
	Kind                 string `json:"kind"`
	DisplayName          string `json:"display_name"`
	LegalName            string `json:"legal_name"`
	BusinessName         string `json:"business_name"`
	BusinessCategory     string `json:"business_category"`
	Description          string `json:"description"`
	Email                string `json:"email"`
	CallbackPhoneE164    string `json:"callback_phone_e164"`
	Website              string `json:"website"`
	PreferredLanguage    string `json:"preferred_language"`
	Timezone             string `json:"timezone"`
	DefaultAddressID     string `json:"default_address_id"`
	DefaultPhoneNumberID string `json:"default_phone_number_id"`
	IsDefault            bool   `json:"is_default"`
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.GetUser(r.Context(), userID(r))
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) patchMe(w http.ResponseWriter, r *http.Request) {
	var in profileInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.PreferredLanguage == "" {
		in.PreferredLanguage = "en"
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	d := pgtype.Date{}
	if in.DateOfBirth != nil {
		d = pgtype.Date{Time: *in.DateOfBirth, Valid: true}
	}
	v, e := s.q.UpdateUserProfile(r.Context(), database.UpdateUserProfileParams{ID: userID(r), LegalFirstName: optional(in.LegalFirstName), LegalMiddleName: optional(in.LegalMiddleName), LegalLastName: optional(in.LegalLastName), PreferredName: optional(in.PreferredName), DateOfBirth: d, PersonalPhoneE164: optional(in.PersonalPhoneE164), PreferredLanguage: in.PreferredLanguage, Timezone: in.Timezone})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) listAddresses(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.ListAddresses(r.Context(), userID(r))
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v})
}
func addressParams(in addressInput, id, user pgtype.UUID) database.CreateAddressParams {
	return database.CreateAddressParams{ID: id, UserID: user, Label: in.Label, AddressLine1: in.AddressLine1, AddressLine2: optional(in.AddressLine2), Locality: in.Locality, Region: optional(in.Region), PostalCode: optional(in.PostalCode), CountryCode: in.CountryCode, FormattedAddress: in.FormattedAddress, Latitude: in.Latitude, Longitude: in.Longitude, IsDefault: in.IsDefault}
}
func (s *Server) createAddress(w http.ResponseWriter, r *http.Request) {
	var in addressInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Label == "" || in.AddressLine1 == "" || in.Locality == "" || len(in.CountryCode) != 2 {
		fail(w, 422, "validation_error", "address fields are invalid", nil)
		return
	}
	id, e := uuidx.New()
	if e != nil {
		fail(w, 500, "internal_error", "could not generate id", nil)
		return
	}
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if in.IsDefault {
		if e = q.ClearDefaultAddresses(r.Context(), userID(r)); e != nil {
			dbFail(w, e)
			return
		}
	}
	v, e := q.CreateAddress(r.Context(), addressParams(in, id, userID(r)))
	if e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func (s *Server) updateAddress(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in addressInput
	if !decodeJSON(w, r, &in) {
		return
	}
	v, e := s.q.UpdateAddress(r.Context(), database.UpdateAddressParams{Label: in.Label, AddressLine1: in.AddressLine1, AddressLine2: optional(in.AddressLine2), Locality: in.Locality, Region: optional(in.Region), PostalCode: optional(in.PostalCode), CountryCode: in.CountryCode, FormattedAddress: in.FormattedAddress, Latitude: in.Latitude, Longitude: in.Longitude, ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) deleteAddress(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	n, e := s.q.DeleteAddress(r.Context(), database.DeleteAddressParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if n == 0 {
		fail(w, 404, "not_found", "address not found", nil)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) defaultAddress(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if e = q.ClearDefaultAddresses(r.Context(), userID(r)); e != nil {
		dbFail(w, e)
		return
	}
	v, e := q.SetDefaultAddress(r.Context(), database.SetDefaultAddressParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) listCallerProfiles(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.ListCallerProfiles(r.Context(), userID(r))
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v})
}
func callerIDs(in callerProfileInput) (pgtype.UUID, pgtype.UUID, error) {
	a, e := nullableUUID(in.DefaultAddressID)
	if e != nil {
		return a, pgtype.UUID{}, e
	}
	p, e := nullableUUID(in.DefaultPhoneNumberID)
	return a, p, e
}
func (s *Server) createCallerProfile(w http.ResponseWriter, r *http.Request) {
	var in callerProfileInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Kind != "personal" && in.Kind != "business" {
		fail(w, 422, "validation_error", "kind must be personal or business", nil)
		return
	}
	if in.PreferredLanguage == "" {
		in.PreferredLanguage = "en"
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	a, p, e := callerIDs(in)
	if e != nil {
		fail(w, 422, "validation_error", "default ids must be UUIDs", nil)
		return
	}
	id, _ := uuidx.New()
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if in.IsDefault {
		if e = q.ClearDefaultCallerProfiles(r.Context(), userID(r)); e != nil {
			dbFail(w, e)
			return
		}
	}
	v, e := q.CreateCallerProfile(r.Context(), database.CreateCallerProfileParams{ID: id, UserID: userID(r), Kind: in.Kind, DisplayName: in.DisplayName, LegalName: optional(in.LegalName), BusinessName: optional(in.BusinessName), BusinessCategory: optional(in.BusinessCategory), Description: optional(in.Description), Email: optional(in.Email), CallbackPhoneE164: optional(in.CallbackPhoneE164), Website: optional(in.Website), PreferredLanguage: in.PreferredLanguage, Timezone: in.Timezone, DefaultAddressID: a, DefaultPhoneNumberID: p, IsDefault: in.IsDefault})
	if e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func (s *Server) updateCallerProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in callerProfileInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.PreferredLanguage == "" {
		in.PreferredLanguage = "en"
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	a, p, e := callerIDs(in)
	if e != nil {
		fail(w, 422, "validation_error", "default ids must be UUIDs", nil)
		return
	}
	v, e := s.q.UpdateCallerProfile(r.Context(), database.UpdateCallerProfileParams{Kind: in.Kind, DisplayName: in.DisplayName, LegalName: optional(in.LegalName), BusinessName: optional(in.BusinessName), BusinessCategory: optional(in.BusinessCategory), Description: optional(in.Description), Email: optional(in.Email), CallbackPhoneE164: optional(in.CallbackPhoneE164), Website: optional(in.Website), PreferredLanguage: in.PreferredLanguage, Timezone: in.Timezone, DefaultAddressID: a, DefaultPhoneNumberID: p, ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) deleteCallerProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	if e := s.q.ArchiveCallerProfile(r.Context(), database.ArchiveCallerProfileParams{ID: id, UserID: userID(r)}); e != nil {
		dbFail(w, e)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) defaultCallerProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	tx, e := s.pool.Begin(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	q := database.New(tx)
	if e = q.ClearDefaultCallerProfiles(r.Context(), userID(r)); e != nil {
		dbFail(w, e)
		return
	}
	v, e := q.SetDefaultCallerProfile(r.Context(), database.SetDefaultCallerProfileParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	if e = tx.Commit(r.Context()); e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
