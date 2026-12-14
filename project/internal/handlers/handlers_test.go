package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"lr2/internal/models"
)

func TestCSVSafe(t *testing.T) {
	cases := map[string]string{
		"обычный текст": "обычный текст",
		"=SUM(A1:A2)":   "'=SUM(A1:A2)",
		"+7 999":        "'+7 999",
		"-cmd":          "'-cmd",
		"@x":            "'@x",
		"":              "",
	}
	for in, want := range cases {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTemplatesRender(t *testing.T) {
	h, err := New(nil, nil, nil, nil, "../../web/templates")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/expenses", nil)
	w := httptest.NewRecorder()
	h.render(w, r, 200, "expenses.html", pageData{
		Title: "Список трат", UserEmail: "a@b.c", Path: "/expenses",
		Filtered: true, ExportQuery: "?category=2&from=2025-01-01",
		Expenses: []models.Expense{{ID: 1, Amount: 10, Description: "x"}},
	})
	body := w.Body.String()
	for _, want := range []string{
		`href="/expenses/export?category=2&amp;from=2025-01-01"`,
		`class="active">Список`,
		`href="/expenses/export">Экспорт`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в HTML нет %q", want)
		}
	}
}
