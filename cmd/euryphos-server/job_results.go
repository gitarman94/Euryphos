package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const (
	defaultJobResultsPageSize = 25
	maxJobResultsPageSize     = 100
)

// jobResults returns a bounded page of per-device outcomes for one execution job.
func (s *Server) jobResults(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.PathValue("id"))
	if jobID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_id"})
		return
	}

	page, err := positivePageParameter(r, "page", 1, int(^uint(0)>>1))
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	pageSize, err := positivePageParameter(r, "page_size", defaultJobResultsPageSize, maxJobResultsPageSize)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "maximum": maxJobResultsPageSize})
		return
	}
	maxInt := int(^uint(0) >> 1)
	if page-1 > maxInt/pageSize {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	offset := (page - 1) * pageSize

	ctx := r.Context()
	var jobStatus string
	if err := s.db.QueryRowContext(ctx, "SELECT status FROM jobs WHERE id=?", jobID).Scan(&jobStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "job_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "job_read_failed"})
		}
		return
	}

	statusRows, err := s.db.QueryContext(ctx, "SELECT status,COUNT(*),SUM(CASE WHEN result IS NOT NULL AND length(trim(result))>0 THEN 1 ELSE 0 END) FROM job_targets WHERE job_id=? GROUP BY status", jobID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_result_summary_failed"})
		return
	}
	statusCounts := make(map[string]int)
	var total, resultCount int
	for statusRows.Next() {
		var status string
		var count, withResult int
		if err := statusRows.Scan(&status, &count, &withResult); err != nil {
			_ = statusRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "job_result_summary_failed"})
			return
		}
		statusCounts[status] = count
		total += count
		resultCount += withResult
	}
	if err := statusRows.Err(); err != nil {
		_ = statusRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "job_result_summary_failed"})
		return
	}
	if err := statusRows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_result_summary_failed"})
		return
	}

	rows, err := s.db.QueryContext(ctx, "SELECT t.device_id,COALESCE(d.hostname,''),t.status,t.result,t.error,t.updated_at FROM job_targets t JOIN devices d ON d.id=t.device_id WHERE t.job_id=? ORDER BY t.updated_at DESC,t.device_id LIMIT ? OFFSET ?", jobID, pageSize, offset)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_results_read_failed"})
		return
	}
	defer rows.Close()

	items := make([]map[string]any, 0, pageSize)
	for rows.Next() {
		var deviceID, hostname, status, updatedAt string
		var result, failure sql.NullString
		if err := rows.Scan(&deviceID, &hostname, &status, &result, &failure, &updatedAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_results_read_failed"})
			return
		}
		var resultValue any
		hasResult := result.Valid && strings.TrimSpace(result.String) != ""
		if hasResult {
			if !json.Valid([]byte(result.String)) {
				write(w, http.StatusInternalServerError, response{"error": "stored_job_result_invalid"})
				return
			}
			resultValue = json.RawMessage(result.String)
		}
		items = append(items, map[string]any{
			"device_id": deviceID,
			"hostname": hostname,
			"status": status,
			"result": resultValue,
			"has_result": hasResult,
			"error": failure.String,
			"updated_at": updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_results_read_failed"})
		return
	}

	write(w, http.StatusOK, response{
		"job_id": jobID,
		"job_status": jobStatus,
		"items": items,
		"count": len(items),
		"total": total,
		"result_count": resultCount,
		"status_counts": statusCounts,
		"page": page,
		"page_size": pageSize,
		"has_more": offset+len(items) < total,
	})
}

// positivePageParameter parses a positive query parameter with a fallback and upper bound.
func positivePageParameter(r *http.Request, name string, fallback, maximum int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > maximum {
		return 0, errors.New("page parameter is outside its allowed range")
	}
	return value, nil
}
