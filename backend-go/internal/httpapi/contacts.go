package httpapi

import (
	"net/http"
	"strings"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
)

type contactInput struct {
	Kind             string   `json:"kind"`
	DisplayName      string   `json:"display_name"`
	BusinessCategory string   `json:"business_category"`
	Description      string   `json:"description"`
	PhoneE164        string   `json:"phone_e164"`
	Website          string   `json:"website"`
	Timezone         string   `json:"timezone"`
	AddressLine1     string   `json:"address_line1"`
	AddressLine2     string   `json:"address_line2"`
	Locality         string   `json:"locality"`
	Region           string   `json:"region"`
	PostalCode       string   `json:"postal_code"`
	CountryCode      string   `json:"country_code"`
	FormattedAddress string   `json:"formatted_address"`
	Latitude         *float64 `json:"latitude"`
	Longitude        *float64 `json:"longitude"`
}

func validateContact(in contactInput) map[string]string {
	f := map[string]string{}
	if in.Kind != "person" && in.Kind != "business" {
		f["kind"] = "must be person or business"
	}
	if strings.TrimSpace(in.DisplayName) == "" {
		f["display_name"] = "is required"
	}
	if !validPhone(in.PhoneE164) {
		f["phone_e164"] = "must be E.164"
	}
	if len(f) == 0 {
		return nil
	}
	return f
}
func validPhone(v string) bool {
	if len(v) < 9 || len(v) > 16 || v[0] != '+' || v[1] == '0' {
		return false
	}
	for _, r := range v[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
func (s *Server) listContacts(w http.ResponseWriter, r *http.Request) {
	limit, offset := page(r)
	uid := userID(r)
	search := optional(r.URL.Query().Get("search"))
	var v []database.Contact
	var e error
	if r.URL.Query().Get("sort") == "recent" {
		v, e = s.q.ListContactsByRecentCall(r.Context(), database.ListContactsByRecentCallParams{UserID: uid, Search: search, PageSize: limit, PageOffset: offset})
	} else {
		v, e = s.q.ListContacts(r.Context(), database.ListContactsParams{UserID: uid, Search: search, PageSize: limit, PageOffset: offset})
	}
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v, "pagination": map[string]int32{"limit": limit, "offset": offset}})
}
func (s *Server) getContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.GetContact(r.Context(), database.GetContactParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) createContact(w http.ResponseWriter, r *http.Request) {
	var in contactInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if f := validateContact(in); f != nil {
		fail(w, 422, "validation_error", "contact is invalid", f)
		return
	}
	id, _ := uuidx.New()
	v, e := s.q.CreateContact(r.Context(), database.CreateContactParams{ID: id, UserID: userID(r), Kind: in.Kind, DisplayName: in.DisplayName, BusinessCategory: optional(in.BusinessCategory), Description: optional(in.Description), PhoneE164: in.PhoneE164, Website: optional(in.Website), Timezone: optional(in.Timezone), AddressLine1: optional(in.AddressLine1), AddressLine2: optional(in.AddressLine2), Locality: optional(in.Locality), Region: optional(in.Region), PostalCode: optional(in.PostalCode), CountryCode: optional(in.CountryCode), FormattedAddress: optional(in.FormattedAddress), Latitude: in.Latitude, Longitude: in.Longitude})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func (s *Server) updateContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in contactInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if f := validateContact(in); f != nil {
		fail(w, 422, "validation_error", "contact is invalid", f)
		return
	}
	v, e := s.q.UpdateContact(r.Context(), database.UpdateContactParams{Kind: in.Kind, DisplayName: in.DisplayName, BusinessCategory: optional(in.BusinessCategory), Description: optional(in.Description), PhoneE164: in.PhoneE164, Website: optional(in.Website), Timezone: optional(in.Timezone), AddressLine1: optional(in.AddressLine1), AddressLine2: optional(in.AddressLine2), Locality: optional(in.Locality), Region: optional(in.Region), PostalCode: optional(in.PostalCode), CountryCode: optional(in.CountryCode), FormattedAddress: optional(in.FormattedAddress), Latitude: in.Latitude, Longitude: in.Longitude, ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) deleteContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	if e := s.q.ArchiveContact(r.Context(), database.ArchiveContactParams{ID: id, UserID: userID(r)}); e != nil {
		dbFail(w, e)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) markDNC(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Reason) == "" {
		fail(w, 422, "validation_error", "reason is required", nil)
		return
	}
	v, e := s.q.MarkContactDoNotCall(r.Context(), database.MarkContactDoNotCallParams{Reason: &in.Reason, ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) clearDNC(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	v, e := s.q.ClearContactDoNotCall(r.Context(), database.ClearContactDoNotCallParams{ID: id, UserID: userID(r)})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) listPhoneNumbers(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.ListActiveOutboundPhoneNumbers(r.Context())
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v})
}
func (s *Server) listVoices(w http.ResponseWriter, r *http.Request) {
	v, e := s.q.ListVoices(r.Context(), database.ListVoicesParams{Provider: optional(r.URL.Query().Get("provider")), Locale: optional(r.URL.Query().Get("locale"))})
	if e != nil {
		dbFail(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": v})
}
