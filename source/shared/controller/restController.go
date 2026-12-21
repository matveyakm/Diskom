package restController

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"shared/linkoutbox"
	"shared/report"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// PaginationParams holds pagination query parameters
type PaginationParams struct {
	Limit  int
	Offset int
	Page   int
	Size   int
}

// ParsePaginationParams extracts pagination parameters from request
func ParsePaginationParams(r *http.Request) PaginationParams {
	params := PaginationParams{
		Limit:  20, // Default limit
		Offset: 0,  // Default offset
		Page:   1,  // Default page
		Size:   20, // Default size
	}

	// Parse limit
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if limit, err := strconv.Atoi(limitStr); err == nil && limit > 0 {
			params.Limit = limit
			params.Size = limit
		}
	}

	// Parse offset
	if offsetStr := r.URL.Query().Get("offset"); offsetStr != "" {
		if offset, err := strconv.Atoi(offsetStr); err == nil && offset >= 0 {
			params.Offset = offset
			// Calculate page number from offset and limit
			if params.Limit > 0 {
				params.Page = (offset / params.Limit) + 1
			}
		}
	}

	// Parse page number (alternative to offset)
	if pageStr := r.URL.Query().Get("page"); pageStr != "" {
		if page, err := strconv.Atoi(pageStr); err == nil && page > 0 {
			params.Page = page
			params.Offset = (page - 1) * params.Limit
		}
	}

	// Parse size (alternative to limit)
	if sizeStr := r.URL.Query().Get("size"); sizeStr != "" {
		if size, err := strconv.Atoi(sizeStr); err == nil && size > 0 {
			params.Size = size
			params.Limit = size
			// Recalculate offset if page is set
			if params.Page > 0 {
				params.Offset = (params.Page - 1) * params.Size
			}
		}
	}

	// Optional: Set maximum limit to prevent abuse
	const maxLimit = 100
	if params.Limit > maxLimit {
		params.Limit = maxLimit
		params.Size = maxLimit
	}

	return params
}

// PaginatedResponse represents a paginated API response
type PaginatedResponse struct {
	Data       interface{} `json:"data"`
	Pagination Pagination  `json:"pagination"`
}

// Pagination contains pagination metadata
type Pagination struct {
	CurrentPage int   `json:"current_page"`
	PageSize    int   `json:"page_size"`
	TotalPages  int   `json:"total_pages"`
	TotalCount  int64 `json:"total_count"`
	HasNext     bool  `json:"has_next"`
	HasPrevious bool  `json:"has_previous"`
	Offset      int   `json:"offset"`
	Limit       int   `json:"limit"`
}

// CRUDRepository handles basic CRUD operations for any GORM model
type CRUDRepository[T any] struct {
	db         *gorm.DB
	tableName  string
	httpClient *http.Client
	// ReportSlots — реестр заполнителей слотов печати (shared/report).
	// nil = обычная печать без сборки; задаёт main.go сервиса при наличии
	// слотов/if в шаблоне (без регистрации — громкая 500, а не пропуск).
	ReportSlots map[string]report.SlotFunc
	// LinkOutboxEnabled включает запись рёбер document_link в локальный outbox.
	// Задаётся app.go только при наличии APP_REF и DOCUMENT_LINK_URL.
	LinkOutboxEnabled bool
	AppRef            string
}

// NewCRUDRepository creates a new repository instance
func NewCRUDRepository[T any](db *gorm.DB, tableName string) *CRUDRepository[T] {
	return &CRUDRepository[T]{
		db:        db,
		tableName: tableName,
		httpClient: &http.Client{
			Timeout: refRequestTimeout,
		},
	}
}

// HandleRequest routes HTTP requests to appropriate handlers
func (r *CRUDRepository[T]) HandleRequest(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodPost:
		r.Create(w, req)
	case http.MethodGet:
		r.Get(w, req)
	case http.MethodPut:
		r.Update(w, req)
	case http.MethodDelete:
		r.Delete(w, req)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// Create handles POST requests to create a new record
func (r *CRUDRepository[T]) Create(w http.ResponseWriter, req *http.Request) {
	// Печать — на том же роуте (см. print_handler.go): новых роутов не заводим.
	if format := req.URL.Query().Get("print"); format != "" {
		r.handlePrintBuild(w, req)
		return
	}
	// Накопление (ACCUMULATE): отдельный путь только когда spec задан и валиден;
	// без него — старый код ниже без изменений. Кривой spec — громкий 500.
	if spec, active, err := accumulateActive(); err != nil {
		r.writeError(w, "Invalid ACCUMULATE configuration", http.StatusInternalServerError)
		return
	} else if active {
		r.createAccumulated(w, req, spec)
		return
	}
	var entity T
	if err := json.NewDecoder(req.Body).Decode(&entity); err != nil {
		r.writeError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	defer req.Body.Close()

	// Ключ идемпотентности (env IDEMPOTENCY_COLUMN; без него поведение прежнее).
	idemCol, idemErr := idempotencyColumn()
	if idemErr != nil {
		r.writeError(w, "Invalid IDEMPOTENCY_COLUMN configuration: "+idemErr.Error(), http.StatusInternalServerError)
		return
	}

	// Начинаем транзакцию
	tx := r.db.Begin()
	if tx.Error != nil {
		r.writeError(w, "Failed to start transaction", http.StatusInternalServerError)
		return
	}

	// Повторная доставка POST с тем же ключом: строку уже создали — отдаём её
	// (200), а не плодим дубль. Advisory-lock держится до конца транзакции.
	if idemCol != "" {
		existing, found, ierr := r.idempotentHit(tx, idemCol, &entity)
		if ierr != nil {
			tx.Rollback()
			r.writeError(w, "Failed to check idempotency key: "+ierr.Error(), http.StatusInternalServerError)
			return
		}
		if found {
			tx.Rollback()
			r.writeJSONResponse(w, existing, http.StatusOK)
			return
		}
	}

	// Выполняем операцию в транзакции
	if err := tx.Table(r.tableName).Create(&entity).Error; err != nil {
		tx.Rollback() // Откат при ошибке
		r.writeError(w, "Failed to create record: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Автогенерация "Кода" (см. dnumber.go): пустой dnumber + DNUMBER_PREFIX.
	if prefix := dnumberPrefix(); prefix != "" {
		if err := fillDnumber(tx, r.tableName, &entity, prefix); err != nil {
			tx.Rollback()
			r.writeError(w, "Failed to assign document number: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// Связь с основанием — в ту же транзакцию, через локальный outbox.
	// При выключенном link (нет env) поведение не меняется.
	if r.LinkOutboxEnabled {
		if carrier, ok := any(&entity).(linkoutbox.BasisCarrier); ok {
			parentID, parentEndpoint := carrier.Basis()
			// Пара основания: либо полная, либо отсутствует целиком (корень).
			if err := validateBasisPair(parentID, parentEndpoint); err != nil {
				tx.Rollback()
				r.writeError(w, "Invalid document basis: "+err.Error(), http.StatusBadRequest)
				return
			}
			if parentID > 0 && parentEndpoint != "" {
				if idc, ok := any(&entity).(linkoutbox.IDCarrier); ok {
					if err := linkoutbox.Enqueue(tx, parentEndpoint, parentID, r.AppRef, idc.GetID(), 0); err != nil {
						tx.Rollback()
						r.writeError(w, "Failed to enqueue document link: "+err.Error(), http.StatusInternalServerError)
						return
					}
				}
			}
		}
	}

	// Если все успешно - коммитим
	if err := tx.Commit().Error; err != nil {
		r.writeError(w, "Failed to commit transaction: "+err.Error(), http.StatusInternalServerError)
		return
	}
	r.writeJSONResponse(w, entity, http.StatusCreated)
}

// Get handles GET requests with pagination support
func (r *CRUDRepository[T]) Get(w http.ResponseWriter, req *http.Request) {
	// Выдача готового файла печати (см. print_handler.go).
	if req.URL.Query().Get("print") == "file" {
		r.handlePrintFile(w, req)
		return
	}
	if format := req.URL.Query().Get("print"); format != "" {
		r.writeError(w, "Invalid print request: building is POST-only, download via ?print=file&token=", http.StatusBadRequest)
		return
	}
	// Check if this is a single record request or paginated list request
	id := req.URL.Query().Get("id")
	if id != "" {
		r.getByID(w, req, id)
		return
	}

	// Актуальная версия на дату: ?actual=<поле>&at=<дата> — одна строка,
	// максимальная <поле> среди field <= at (поле задаётся вызывающим;
	// дефолтная договорённость — ddate; точечная настройка под сущность
	// не требует схемы: поле — параметр запроса, а не конфига).
	if req.URL.Query().Get("actual") != "" {
		r.getActual(w, req)
		return
	}

	// Handle paginated list request
	r.getList(w, req)
}

// getActual отвечает на вопрос «какая версия актуальна на дату»:
// новейшая строка, у которой <field> <= <at> (поле не NULL).
// Соседние exact-фильтры учитываются (напр. id_committee=1 — актуальная
// символика конкретного комитета). Нет такой — честный 404, а не пусто.
func (r *CRUDRepository[T]) getActual(w http.ResponseWriter, req *http.Request) {
	field := strings.TrimSpace(req.URL.Query().Get("actual"))
	if !reFilterColumn.MatchString(field) {
		r.writeError(w, "Invalid actual parameter: want a column name", http.StatusBadRequest)
		return
	}
	at, ok := parseActualDate(strings.TrimSpace(req.URL.Query().Get("at")))
	if !ok {
		r.writeError(w, "Invalid at parameter: want RFC3339 or YYYY-MM-DD date", http.StatusBadRequest)
		return
	}
	params := req.URL.Query()
	filtered, err := applyFieldFilters(r.db.Table(r.tableName), stripActualParams(params))
	if err != nil {
		r.writeError(w, "Invalid filter parameter: "+err.Error(), http.StatusBadRequest)
		return
	}
	if empty, ierr := hasEmptyIn(params); ierr != nil {
		r.writeError(w, "Invalid filter parameter: "+ierr.Error(), http.StatusBadRequest)
		return
	} else if empty {
		r.writeError(w, "Actual version not found", http.StatusNotFound)
		return
	}
	var entity T
	q := filtered.Where(field+" IS NOT NULL").Where(field+" <= ?", at).Order(field + " DESC").First(&entity)
	if q.Error != nil {
		if q.Error == gorm.ErrRecordNotFound {
			r.writeError(w, "Actual version not found", http.StatusNotFound)
			return
		}
		r.writeError(w, "Failed to find actual version: "+q.Error.Error(), http.StatusInternalServerError)
		return
	}
	r.writeJSONResponse(w, entity, http.StatusOK)
}

// stripActualParams выкидывает служебные ключи actual/at (и зарезервированные
// — через общий splitFilterKey), чтобы applyFieldFilters их не тронул.
func stripActualParams(params map[string][]string) map[string][]string {
	out := make(map[string][]string, len(params))
	for k, v := range params {
		if k == "actual" || k == "at" {
			continue
		}
		if _, ok := splitFilterKey(k); !ok {
			continue
		}
		out[k] = v
	}
	return out
}

// parseActualDate принимает RFC3339 или YYYY-MM-DD (день — как начало суток UTC).
func parseActualDate(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// getByID retrieves a single record by ID
func (r *CRUDRepository[T]) getByID(w http.ResponseWriter, req *http.Request, idStr string) {
	id, err := strconv.Atoi(idStr)
	if err != nil {
		r.writeError(w, "Invalid id parameter", http.StatusBadRequest)
		return
	}

	var entity T
	if err := r.db.Table(r.tableName).Where("id = ?", id).First(&entity).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			r.writeError(w, "Record not found", http.StatusNotFound)
			return
		}
		r.writeError(w, "Failed to retrieve record: "+err.Error(), http.StatusInternalServerError)
		return
	}

	r.writeJSONResponse(w, entity, http.StatusOK)
}

// getList retrieves a paginated list of records
func (r *CRUDRepository[T]) getList(w http.ResponseWriter, req *http.Request) {
	// Parse pagination parameters
	paginationParams := ParsePaginationParams(req)

	// Query builder
	query := r.db.Table(r.tableName)

	// Distinct column values for the checkbox filter list. Describes the
	// column, so row filters/pagination/sorting are ignored by design.
	params := req.URL.Query()
	if column, like, limit, ok, err := parseDistinct(params); err != nil {
		r.writeError(w, "Invalid distinct parameter: "+err.Error(), http.StatusBadRequest)
		return
	} else if ok {
		r.getDistinct(w, req.URL.Query(), column, like, limit)
		return
	}

	// Excel-style column filters: exact match + __suffix operators.
	// The legacy ?filter= flag is accepted but no longer required
	// (kept as a reserved word for old clients).
	filtered, ferr := applyFieldFilters(query, params)
	if ferr != nil {
		r.writeError(w, "Invalid filter parameter: "+ferr.Error(), http.StatusBadRequest)
		return
	}
	query = filtered

	// "Match nothing": any __in present but empty (all checkboxes cleared).
	if empty, ierr := hasEmptyIn(params); ierr != nil {
		r.writeError(w, "Invalid filter parameter: "+ierr.Error(), http.StatusBadRequest)
		return
	} else if empty {
		r.writeJSONResponse(w, PaginatedResponse{
			Data:       []T{},
			Pagination: Pagination{Limit: paginationParams.Limit, Offset: paginationParams.Offset},
		}, http.StatusOK)
		return
	}

	// Batch fetch by primary keys: ?ids=1,2,3 (see expand.go).
	if idsRaw := req.URL.Query().Get("ids"); idsRaw != "" {
		ids, err := parseIDs(idsRaw)
		if err != nil {
			r.writeError(w, "Invalid ids parameter: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(ids) == 0 {
			r.writeJSONResponse(w, PaginatedResponse{
				Data:       []T{},
				Pagination: Pagination{Limit: paginationParams.Limit, Offset: paginationParams.Offset},
			}, http.StatusOK)
			return
		}
		query = query.Where("id IN ?", ids)
	}

	// Global substring search across local columns (?q=&q_fields=).
	if fields, pattern, ok, serr := parseSearch(params); serr != nil {
		r.writeError(w, "Invalid search parameter: "+serr.Error(), http.StatusBadRequest)
		return
	} else if ok {
		query = applySearch(query, fields, pattern)
	}

	// Get total count for pagination metadata
	var totalCount int64
	if err := query.Count(&totalCount).Error; err != nil {
		r.writeError(w, "Failed to count records", http.StatusInternalServerError)
		return
	}

	// Ordering: validated ?sort=&order=, historical default keeps history.
	orderClause, oerr := parseSortOrder(params)
	if oerr != nil {
		r.writeError(w, "Invalid sort parameter: "+oerr.Error(), http.StatusBadRequest)
		return
	}

	// Apply pagination with proper ordering
	var entities []T
	err := query.
		Offset(paginationParams.Offset).
		Limit(paginationParams.Limit).
		Order(orderClause).
		Find(&entities).Error

	if err != nil {
		r.writeError(w, "Failed to retrieve records: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Reference expansion: ?expand=id_department:department_directory (see expand.go).
	// Enriched rows carry "<column>_name"; the raw ids stay untouched.
	var data any = entities
	if expandRaw := req.URL.Query().Get("expand"); expandRaw != "" {
		specs, err := parseExpand(expandRaw)
		if err != nil {
			r.writeError(w, "Invalid expand parameter: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(specs) > 0 {
			raw, err := json.Marshal(entities)
			if err != nil {
				r.writeError(w, "Failed to encode records", http.StatusInternalServerError)
				return
			}
			var rows []map[string]any
			if err := json.Unmarshal(raw, &rows); err != nil {
				r.writeError(w, "Failed to encode records", http.StatusInternalServerError)
				return
			}
			enrichRows(forwardedHTTPClient(r.httpClient, req.Header), rows, specs)
			data = rows
		}
	}

	// Calculate pagination metadata
	totalPages := int((totalCount + int64(paginationParams.Limit) - 1) / int64(paginationParams.Limit))
	hasNext := paginationParams.Offset+paginationParams.Limit < int(totalCount)
	hasPrevious := paginationParams.Offset > 0

	// Build response
	response := PaginatedResponse{
		Data: data,
		Pagination: Pagination{
			CurrentPage: paginationParams.Page,
			PageSize:    len(entities),
			TotalPages:  totalPages,
			TotalCount:  totalCount,
			HasNext:     hasNext,
			HasPrevious: hasPrevious,
			Offset:      paginationParams.Offset,
			Limit:       paginationParams.Limit,
		},
	}

	r.writeJSONResponse(w, response, http.StatusOK)
}

// Update handles PUT requests to update an existing record
func (r *CRUDRepository[T]) Update(w http.ResponseWriter, req *http.Request) {
	// Тело читаем один раз в байты, дальше две расшифровки: структура
	// (id-фолбэк и эхо в ответе) и map (какие колонки реально прислали).
	// Пишем ровно присланные ключи: struct-Update пропускает нулевые
	// значения, поэтому PUT {status: 0} молча никуда не вёл и отвечал 404.
	// Присланный null колонку не затирает (мина dnumber цела), id из SET
	// исключён (это идентичность строки, а не данные).
	rawBody, err := io.ReadAll(http.MaxBytesReader(w, req.Body, updateMaxBodyBytes))
	if err != nil {
		r.writeError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	defer req.Body.Close()
	var entity T
	if err := json.Unmarshal(rawBody, &entity); err != nil {
		r.writeError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	var sent map[string]any
	if err := json.Unmarshal(rawBody, &sent); err != nil {
		r.writeError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Накопление: balance руками запрещён (400), пересчёт — после успешной
	// записи в той же транзакции. Без spec — ничего не меняется.
	accSpec, accActive, accErr := accumulateActive()
	if accErr != nil {
		r.writeError(w, "Invalid ACCUMULATE configuration", http.StatusInternalServerError)
		return
	}
	if accActive {
		if err := rejectAccumulateBalance(sent, accSpec); err != nil {
			r.writeError(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !r.accumulateModelOK(accSpec) {
			r.writeError(w, "Accumulate columns not in model", http.StatusInternalServerError)
			return
		}
	}

	// Получаем ID из URL или из тела запроса. Из тела — по сырому JSON,
	// а не через интерфейс модели: модели объявляют GetID на указателе,
	// и assertion на значении T молча не срабатывал (мимо — 400 даже при
	// корректном id в теле). Sprintf ровняет числа и строки ("62" и 62).
	id := req.URL.Query().Get("id")
	if id == "" {
		idValue, present := sent["id"]
		if !present || idValue == nil {
			r.writeError(w, "Missing id parameter", http.StatusBadRequest)
			return
		}
		id = fmt.Sprintf("%v", idValue)
	}

	// Пишем только известные колонки таблицы: в теле от пайплайнов бывают
	// служебные ключи контекста (id_system_object и т.п.) — их в SET нельзя
	// (БД ответит "column does not exist"). Раньше их тихо ронял декодер
	// в структуру; теперь фильтруем явно по схеме (id и null — мимо).
	columns := r.updateColumns(sent)
	if len(columns) == 0 {
		r.writeError(w, "Nothing to update", http.StatusBadRequest)
		return
	}

	// Начинаем транзакцию
	tx := r.db.Begin()
	if tx.Error != nil {
		r.writeError(w, "Failed to start transaction", http.StatusInternalServerError)
		return
	}

	result := tx.Table(r.tableName).Where("id = ?", id).Select(columns).Updates(&entity)
	if result.Error != nil {
		tx.Rollback()
		r.writeError(w, "Failed to update record: "+result.Error.Error(), http.StatusInternalServerError)
		return
	}

	if result.RowsAffected == 0 {
		tx.Rollback()
		r.writeError(w, "Record not found", http.StatusNotFound)
		return
	}

	if accActive {
		if err := r.refreshAccumulated(tx, accSpec); err != nil {
			tx.Rollback()
			r.writeError(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit().Error; err != nil {
		r.writeError(w, "Failed to commit transaction: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// Получаем обновленную запись
	var updatedEntity T
	if err := r.db.Table(r.tableName).Where("id = ?", id).First(&updatedEntity).Error; err != nil {
		// Если не удалось получить, возвращаем то, что обновили
		r.writeJSONResponse(w, entity, http.StatusOK)
		return
	}
	r.writeJSONResponse(w, updatedEntity, http.StatusOK)
}

// updateMaxBodyBytes — кап тела PUT (файлы идут отдельным endpoint,
// обычным строкам с запасом хватает).
const updateMaxBodyBytes int64 = 2 << 20

// updateColumns возвращает присланные ключи тела, являющиеся колонками
// таблицы (кроме id и null). Незнакомые ключи контекста отбрасываются.
func (r *CRUDRepository[T]) updateColumns(sent map[string]any) []string {
	var zero T
	stmt := &gorm.Statement{DB: r.db}
	if err := stmt.Parse(&zero); err != nil {
		return nil
	}
	columns := make([]string, 0, len(sent))
	for col, val := range sent {
		if col == "id" || val == nil {
			continue
		}
		if _, ok := stmt.Schema.FieldsByDBName[col]; !ok {
			if _, ok := stmt.Schema.FieldsByName[col]; !ok {
				continue
			}
		}
		columns = append(columns, col)
	}
	return columns
}

// Delete handles DELETE requests to remove a record
func (r *CRUDRepository[T]) Delete(w http.ResponseWriter, req *http.Request) {
	// Используем транзакцию для согласованности
	tx := r.db.Begin()
	if tx.Error != nil {
		r.writeError(w, "Failed to start transaction", http.StatusInternalServerError)
		return
	}

	// Накопление: пересчёт после успешного удаления в той же транзакции.
	accSpec, accActive, accErr := accumulateActive()
	if accErr != nil {
		tx.Rollback()
		r.writeError(w, "Invalid ACCUMULATE configuration", http.StatusInternalServerError)
		return
	}
	if accActive && !r.accumulateModelOK(accSpec) {
		tx.Rollback()
		r.writeError(w, "Accumulate columns not in model", http.StatusInternalServerError)
		return
	}

	// Одиночное удаление (?id=): как раньше — 400/404/204.
	if id := req.URL.Query().Get("id"); id != "" {
		idInt, err := strconv.Atoi(id)
		if err != nil {
			tx.Rollback()
			r.writeError(w, "Invalid id parameter", http.StatusBadRequest)
			return
		}
		if err := deleteWhere(w, r, tx, "id = ?", idInt, true); err != nil {
			tx.Rollback()
			return
		}
		if accActive {
			if err := r.refreshAccumulated(tx, accSpec); err != nil {
				tx.Rollback()
				r.writeError(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		if err := tx.Commit().Error; err != nil {
			r.writeError(w, "Failed to commit transaction: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Фильтрованный multi-DELETE (exact/суффиксы/ids — тот же язык, что
	// у списков: applyFieldFilters; зарезервированные ключи мимо).
	// Пустой DELETE — 400, ноль совпадений — 204. Нужен шагам on_delete
	// пайплайнов (чистка проводок и файлов по id_document).
	params := req.URL.Query()

	// Гарда до удаления: ?ids= и/или непустые предикаты фильтра.
	// Пустой ?status= и прочий blank не должны превращаться в снос таблицы.
	var ids []int64
	if idsRaw := params.Get("ids"); idsRaw != "" {
		parsed, err := parseIDs(idsRaw)
		if err != nil {
			tx.Rollback()
			r.writeError(w, "Invalid ids parameter: "+err.Error(), http.StatusBadRequest)
			return
		}
		ids = parsed
	}
	n, err := countPredicates(params)
	if err != nil {
		tx.Rollback()
		r.writeError(w, "Invalid filter parameter: "+err.Error(), http.StatusBadRequest)
		return
	}
	if n == 0 && len(ids) == 0 {
		tx.Rollback()
		r.writeError(w, "Missing id parameter", http.StatusBadRequest)
		return
	}

	filtered, ferr := applyFieldFilters(tx.Table(r.tableName), params)
	if ferr != nil {
		tx.Rollback()
		r.writeError(w, "Invalid filter parameter: "+ferr.Error(), http.StatusBadRequest)
		return
	}
	if empty, ierr := hasEmptyIn(params); ierr != nil {
		tx.Rollback()
		r.writeError(w, "Invalid filter parameter: "+ierr.Error(), http.StatusBadRequest)
		return
	} else if empty {
		tx.Rollback()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(ids) > 0 {
		filtered = filtered.Where("id IN ?", ids)
	}
	result := filtered.Delete(nil)
	if result.Error != nil {
		tx.Rollback()
		r.writeError(w, "Failed to delete records: "+result.Error.Error(), http.StatusInternalServerError)
		return
	}
	if accActive {
		if err := r.refreshAccumulated(tx, accSpec); err != nil {
			tx.Rollback()
			r.writeError(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if err := tx.Commit().Error; err != nil {
		r.writeError(w, "Failed to commit transaction: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// hasDeletePredicate проверяет, есть ли в query хоть один предикат
// (зарезервированные ключи вроде sort/order предикатами не считаются).
func hasDeletePredicate(params map[string][]string) bool {
	for key := range params {
		if _, ok := splitFilterKey(key); ok {
			return true
		}
	}
	return false
}

// deleteWhere удаляет по готовому условию (одиночный путь ?id=);
// notFoundAs404=true — 404 при нуле совпадений, иначе тихий 204.
func deleteWhere[T any](w http.ResponseWriter, r *CRUDRepository[T], tx *gorm.DB, query string, arg any, notFoundAs404 bool) error {
	result := tx.Table(r.tableName).Where(query, arg).Delete(nil)
	if result.Error != nil {
		r.writeError(w, "Failed to delete record: "+result.Error.Error(), http.StatusInternalServerError)
		return result.Error
	}
	if result.RowsAffected == 0 && notFoundAs404 {
		r.writeError(w, "Record not found", http.StatusNotFound)
		return gorm.ErrRecordNotFound
	}
	return nil
}

// getDistinct serves ?distinct=: capped distinct column values for the
// checkbox filter list (see filter.go). Sibling column filters and search
// narrow the list (so the second tab sees only what is left); the column's
// own keys are stripped (picked values must not hide the rest). NULLs are
// excluded (no blanks box in v1). Pagination/sorting are ignored by design.
func (r *CRUDRepository[T]) getDistinct(w http.ResponseWriter, params map[string][]string, column, like string, limit int) {
	sibling := stripOwnColumn(params, column)

	filtered := r.db.Table(r.tableName).Where(column + " IS NOT NULL")
	var err error
	if filtered, err = applyFieldFilters(filtered, sibling); err != nil {
		r.writeError(w, "Invalid filter parameter: "+err.Error(), http.StatusBadRequest)
		return
	}
	if fields, pattern, ok, serr := parseSearch(sibling); serr != nil {
		r.writeError(w, "Invalid search parameter: "+serr.Error(), http.StatusBadRequest)
		return
	} else if ok {
		filtered = applySearch(filtered, fields, pattern)
	}
	if empty, ierr := hasEmptyIn(sibling); ierr != nil {
		r.writeError(w, "Invalid filter parameter: "+ierr.Error(), http.StatusBadRequest)
		return
	} else if empty {
		r.writeJSONResponse(w, DistinctResponse{Data: []any{}, TotalDistinct: 0, Truncated: false}, http.StatusOK)
		return
	}
	if like != "" {
		filtered = filtered.Where("CAST("+column+" AS TEXT) ILIKE ?", "%"+escapeLike(like)+"%")
	}

	var rows []map[string]any
	valuesQuery := filtered.Session(&gorm.Session{}).
		Select("DISTINCT " + column).
		Order(column + " ASC").
		Limit(limit + 1)
	if err := valuesQuery.Find(&rows).Error; err != nil {
		r.writeError(w, "Failed to retrieve distinct values: "+err.Error(), http.StatusInternalServerError)
		return
	}
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	vals := make([]any, 0, len(rows))
	for _, row := range rows {
		vals = append(vals, row[column])
	}

	var total int64
	countQuery := filtered.Session(&gorm.Session{}).Select("COUNT(DISTINCT " + column + ")")
	if err := countQuery.Scan(&total).Error; err != nil {
		r.writeError(w, "Failed to count distinct values: "+err.Error(), http.StatusInternalServerError)
		return
	}

	r.writeJSONResponse(w, DistinctResponse{
		Data:          vals,
		TotalDistinct: total,
		Truncated:     truncated,
	}, http.StatusOK)
}

// Helper function to write JSON response
func (r *CRUDRepository[T]) writeJSONResponse(w http.ResponseWriter, data interface{}, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

// Helper function to write error response
func (r *CRUDRepository[T]) writeError(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
