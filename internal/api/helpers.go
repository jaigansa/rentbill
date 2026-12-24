package api

import (
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rentbill/internal/database/queries"
)

const (
	maxBodyBytes       = 1 << 20  // 1 MB
	maxBackupBodyBytes = 16 << 20 // 16 MB
	maxPageLimit       = 1000
)

func sendInternalError(w http.ResponseWriter, ctx string, err error) {
	if err != nil {
		log.Printf("%s: %v", ctx, err)
	}
	sendError(w, http.StatusInternalServerError, "internal server error")
}

func readLimitedBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return io.ReadAll(r.Body)
}

func sendDBError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		sendError(w, http.StatusNotFound, "not found")
	case errors.Is(err, queries.ErrDuplicateBill), errors.Is(err, queries.ErrDuplicateVacateBill):
		sendError(w, http.StatusConflict, err.Error())
	case errors.Is(err, queries.ErrBillHasPayments):
		sendError(w, http.StatusBadRequest, err.Error())
	default:
		msg := err.Error()
		if strings.Contains(msg, "required") ||
			strings.Contains(msg, "cannot be negative") ||
			strings.Contains(msg, "cannot be less than") ||
			strings.Contains(msg, "water_mode") ||
			strings.Contains(msg, "must be positive") ||
			strings.Contains(msg, "invalid") ||
			strings.Contains(msg, "YYYY-MM") ||
			strings.Contains(msg, "not found") ||
			strings.Contains(msg, "no property") ||
			strings.Contains(msg, "cannot delete") {
			sendError(w, http.StatusBadRequest, msg)
			return
		}
		sendInternalError(w, "db error", err)
	}
}

// parsePagination reads limit and offset query params, defaulting to 0 (no limit).
func parsePagination(r *http.Request) (limit, offset int) {
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			if n > maxPageLimit {
				n = maxPageLimit
			}
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			offset = n
		}
	}
	return
}

// flexFloat unmarshals either a JSON number or a numeric string.
type flexFloat struct {
	val float64
	set bool
}

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		if strings.TrimSpace(unq) == "" {
			return nil
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(unq), 64)
		if err != nil {
			return err
		}
		f.val = v
		f.set = true
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	f.val = v
	f.set = true
	return nil
}
