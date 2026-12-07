package netboxtool

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetAlarmTimeperiodChoices(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/extras/custom-fields/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{
					"id":         4,
					"name":       "alarm_timeperiod",
					"type":       "select",
					"choice_set": map[string]any{"id": float64(9)},
				}},
			})
		case "/api/extras/custom-field-choice-sets/9/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   9,
				"name": "factum_alarm_timeperiod",
				"extra_choices": [][]string{
					{"sla0", "SLA 0"},
					{"sla2", "SLA 2"},
				},
			})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			http.NotFound(w, r)
		}
	})
	got, err := nb.GetAlarmTimeperiodChoices()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Value != "sla0" || got[0].Label != "SLA 0" || got[1].Value != "sla2" {
		t.Fatalf("got = %+v", got)
	}
}

func TestGetAlarmTimeperiodChoicesMissingField(t *testing.T) {
	nb := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
	})
	got, err := nb.GetAlarmTimeperiodChoices()
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("got = %+v, want nil", got)
	}
}
