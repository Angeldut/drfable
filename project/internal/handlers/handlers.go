package handlers

import (
	"bytes"
	"encoding/csv"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"lr2/internal/auth"
	"lr2/internal/models"
	"lr2/internal/repository"
)

const dateLayout = "2006-01-02"

type Handler struct {
	repo       *repository.ExpenseRepository
	categories *repository.CategoryRepository
	users      *repository.UserRepository
	sessions   *repository.SessionRepository
	templates  map[string]*template.Template
	dummyHash  []byte
}

type pageData struct {
	Title       string
	Expenses    []models.Expense
	Total       float64
	Error       string
	ID          int64
	Amount      string
	Description string
	Date        string
	CategoryID  int64
	Categories  []models.Category
	From        string
	To          string
	Filtered    bool

	UserEmail string
	FormEmail string
	Info      string

	Year int

	Path        string 
	ExportQuery string 
}

func New(
	repo *repository.ExpenseRepository,
	categories *repository.CategoryRepository,
	users *repository.UserRepository,
	sessions *repository.SessionRepository,
	templatesDir string,
) (*Handler, error) {
	layout := filepath.Join(templatesDir, "layout.html")
	h := &Handler{
		repo: repo, categories: categories, users: users, sessions: sessions,
		templates: make(map[string]*template.Template),
	}

	dummy, err := bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	h.dummyHash = dummy

	for _, page := range []string{"expenses.html", "add.html", "edit.html", "login.html", "register.html", "stats.html", "404.html", "500.html"} {
		t, err := template.ParseFiles(layout, filepath.Join(templatesDir, page))
		if err != nil {
			return nil, err
		}
		h.templates[page] = t
	}
	return h, nil
}

func currentUserID(r *http.Request) int64 {
	u, _ := auth.UserFromContext(r.Context())
	return u.ID
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, status int, page string, data pageData) {
	if u, ok := auth.UserFromContext(r.Context()); ok {
		data.UserEmail = u.Email
	}
	data.Path = r.URL.Path
	var buf bytes.Buffer
	if err := h.templates[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		log.Printf("render %s: %v", page, err)
		http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID := currentUserID(r)
	filter, filterErr := parseFilter(r.URL.Query())
	status := http.StatusOK
	if filterErr != "" {
		status = http.StatusBadRequest
	}

	categories, err := h.categories.GetAll(ctx)
	if err != nil {
		log.Printf("list categories: %v", err)
		h.ServerError(w, r)
		return
	}

	expenses, err := h.repo.GetAll(ctx, userID, filter)
	if err != nil {
		log.Printf("list expenses: %v", err)
		h.ServerError(w, r)
		return
	}
	total, err := h.repo.Total(ctx, userID, filter)
	if err != nil {
		log.Printf("total expenses: %v", err)
		h.ServerError(w, r)
		return
	}

	data := pageData{
		Title:      "Список трат",
		Expenses:   expenses,
		Total:      total,
		Error:      filterErr,
		Categories: categories,
		CategoryID: filter.CategoryID,
		Filtered:   filter.Active(),
	}
	if filter.Active() {
		data.ExportQuery = "?" + r.URL.RawQuery
	}
	if !filter.From.IsZero() {
		data.From = filter.From.Format(dateLayout)
	}
	if !filter.To.IsZero() {
		data.To = filter.To.Format(dateLayout)
	}
	h.render(w, r, status, "expenses.html", data)
}

func (h *Handler) NewForm(w http.ResponseWriter, r *http.Request) {
	categories, err := h.categories.GetAll(r.Context())
	if err != nil {
		log.Printf("list categories: %v", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, http.StatusOK, "add.html", pageData{
		Title:      "Добавить трату",
		Date:       time.Now().Format(dateLayout),
		Categories: categories,
	})
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Некорректная форма", http.StatusBadRequest)
		return
	}

	categories, err := h.categories.GetAll(r.Context())
	if err != nil {
		log.Printf("list categories: %v", err)
		h.ServerError(w, r)
		return
	}

	amountStr := strings.TrimSpace(r.FormValue("amount"))
	description := strings.TrimSpace(r.FormValue("description"))
	dateStr := r.FormValue("date")
	categoryID, categoryOK := parseCategoryID(r.FormValue("category"), categories)

	fail := func(msg string) {
		h.render(w, r, http.StatusUnprocessableEntity, "add.html", pageData{
			Title: "Добавить трату", Error: msg,
			Amount: amountStr, Description: description, Date: dateStr,
			Categories: categories, CategoryID: categoryID,
		})
	}

	amount, date, ok := parseAmountAndDate(amountStr, dateStr, fail)
	if !ok {
		return
	}
	if description == "" {
		fail("Введите описание")
		return
	}
	if !categoryOK {
		fail("Выбрана несуществующая категория")
		return
	}

	if _, err := h.repo.Create(r.Context(), currentUserID(r), amount, description, date, categoryID); err != nil {
		log.Printf("create expense: %v", err)
		fail("Не удалось сохранить трату")
		return
	}
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

func (h *Handler) EditForm(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	expense, err := h.repo.GetByID(r.Context(), currentUserID(r), id)
	if errors.Is(err, repository.ErrNotFound) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("get expense %d: %v", id, err)
		h.ServerError(w, r)
		return
	}

	categories, err := h.categories.GetAll(r.Context())
	if err != nil {
		log.Printf("list categories: %v", err)
		h.ServerError(w, r)
		return
	}

	h.render(w, r, http.StatusOK, "edit.html", pageData{
		Title:       "Редактировать трату",
		ID:          expense.ID,
		Amount:      strconv.FormatFloat(expense.Amount, 'f', 2, 64),
		Description: expense.Description,
		Date:        expense.Date.Format(dateLayout),
		CategoryID:  expense.CategoryID,
		Categories:  categories,
	})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Некорректная форма", http.StatusBadRequest)
		return
	}

	categories, err := h.categories.GetAll(r.Context())
	if err != nil {
		log.Printf("list categories: %v", err)
		h.ServerError(w, r)
		return
	}

	amountStr := strings.TrimSpace(r.FormValue("amount"))
	description := strings.TrimSpace(r.FormValue("description"))
	dateStr := r.FormValue("date")
	categoryID, categoryOK := parseCategoryID(r.FormValue("category"), categories)

	fail := func(msg string) {
		h.render(w, r, http.StatusUnprocessableEntity, "edit.html", pageData{
			Title: "Редактировать трату", Error: msg,
			ID: id, Amount: amountStr, Description: description, Date: dateStr,
			Categories: categories, CategoryID: categoryID,
		})
	}

	amount, date, ok := parseAmountAndDate(amountStr, dateStr, fail)
	if !ok {
		return
	}
	if description == "" {
		fail("Введите описание")
		return
	}
	if !categoryOK {
		fail("Выбрана несуществующая категория")
		return
	}

	err = h.repo.Update(r.Context(), currentUserID(r), id, amount, description, date, categoryID)
	if errors.Is(err, repository.ErrNotFound) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("update expense %d: %v", id, err)
		fail("Не удалось сохранить изменения")
		return
	}

	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	err = h.repo.Delete(r.Context(), currentUserID(r), id)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		log.Printf("delete expense %d: %v", id, err)
		h.ServerError(w, r)
		return
	}
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

func parseID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func parseFilter(q url.Values) (models.ExpenseFilter, string) {
	var f models.ExpenseFilter

	if s := strings.TrimSpace(q.Get("category")); s != "" {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			return models.ExpenseFilter{}, "Некорректная категория в фильтре"
		}
		f.CategoryID = id
	}
	if s := strings.TrimSpace(q.Get("from")); s != "" {
		t, err := time.Parse(dateLayout, s)
		if err != nil {
			return models.ExpenseFilter{}, "Некорректная дата «от» в фильтре"
		}
		f.From = t
	}
	if s := strings.TrimSpace(q.Get("to")); s != "" {
		t, err := time.Parse(dateLayout, s)
		if err != nil {
			return models.ExpenseFilter{}, "Некорректная дата «до» в фильтре"
		}
		f.To = t
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.From.After(f.To) {
		return models.ExpenseFilter{}, "Дата «от» не может быть позже даты «до»"
	}
	return f, ""
}
func parseCategoryID(s string, categories []models.Category) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	for _, c := range categories {
		if c.ID == id {
			return id, true
		}
	}
	return 0, false
}

func parseAmountAndDate(amountStr, dateStr string, fail func(string)) (amount float64, date time.Time, ok bool) {
	amount, err := strconv.ParseFloat(strings.ReplaceAll(amountStr, ",", "."), 64)
	if err != nil || amount <= 0 {
		fail("Сумма должна быть положительным числом")
		return 0, time.Time{}, false
	}
	date, err = time.Parse(dateLayout, dateStr)
	if err != nil {
		fail("Укажите корректную дату")
		return 0, time.Time{}, false
	}
	return amount, date, true
}

func (h *Handler) NotFound(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusNotFound, "404.html", pageData{Title: "Страница не найдена"})
}

func (h *Handler) ServerError(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusInternalServerError, "500.html", pageData{Title: "Внутренняя ошибка сервера"})
}

func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	filter, filterErr := parseFilter(r.URL.Query())
	if filterErr != "" {
		http.Error(w, filterErr, http.StatusBadRequest)
		return
	}

	expenses, err := h.repo.GetAll(r.Context(), currentUserID(r), filter)
	if err != nil {
		log.Printf("export expenses: %v", err)
		h.ServerError(w, r)
		return
	}

	var buf bytes.Buffer
	buf.WriteString("\ufeff") 
	cw := csv.NewWriter(&buf)
	cw.Comma = ';' 
	_ = cw.Write([]string{"ID", "Дата", "Описание", "Категория", "Сумма"})
	for _, e := range expenses {
		_ = cw.Write([]string{
			strconv.FormatInt(e.ID, 10),
			e.Date.Format(dateLayout),
			csvSafe(e.Description),
			csvSafe(e.CategoryName),
			strings.Replace(strconv.FormatFloat(e.Amount, 'f', 2, 64), ".", ",", 1),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		log.Printf("export csv: %v", err)
		h.ServerError(w, r)
		return
	}

	filename := "expenses-" + time.Now().Format(dateLayout) + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	w.Header().Set("Cache-Control", "no-store")
	buf.WriteTo(w)
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
