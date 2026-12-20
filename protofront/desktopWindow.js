// Window Manager Class
class DesktopWindow {
  constructor(options = {}) {
    this.id =
      options.id ||
      `window-${Date.now()}-${Math.random().toString(36).substr(2, 9)}`;
    this.title = options.title || "Window";
    this.width = options.width || 600;
    this.height = options.height || 400;
    this.left = options.left || 100;
    this.top = options.top || 100;
    this.data = options.data || [];
    this.columns = options.columns || [];
    this.onSave = options.onSave || null;
    this.onDelete = options.onDelete || null;
    this.onEdit = options.onEdit || null;
    this.onAccept = options.onAccept || null;
    this.parentContainer =
      options.container || document.getElementById("desktop");
    this.element = null;
    this.isDragging = false;
    this.dragStart = { x: 0, y: 0 };
    this.currentFormData = {};
    this.editingId = null;
    this.itemWindow = null; // Reference to ItemWindow instance
    this.itemTitle = options.itemTitle || "Элемент справочника";
    this.itemFields = options.itemFields || options.columns || [];
    this.systemObjectId = options.systemObjectId || null;
    this.systemObjectGroupId = options.systemObjectGroupId || null;
  }

  // Create window HTML structure
  render() {
    // Create window container
    const windowDiv = document.createElement("div");
    windowDiv.className = "desktop-window";
    windowDiv.id = this.id;
    windowDiv.style.width = `${this.width}px`;
    windowDiv.style.height = `${this.height}px`;
    windowDiv.style.left = `${this.left}px`;
    windowDiv.style.top = `${this.top}px`;
    windowDiv.style.zIndex = this.getHighestZIndex() + 1;

    // Window header
    const header = document.createElement("div");
    header.className = "window-header";
    header.innerHTML = `
      <div class="window-title">
        <span class="window-title-icon">📄</span>
        <span>${this.escapeHtml(this.title)}</span>
      </div>
      <div class="window-controls">
        <button class="window-btn window-minimize" title="Свернуть">─</button>
        <button class="window-btn window-maximize" title="Развернуть">□</button>
        <button class="window-btn window-close" title="Закрыть">✕</button>
      </div>
    `;

    // Window content
    const content = document.createElement("div");
    content.className = "window-content";

    // Toolbar
    const toolbar = document.createElement("div");
    toolbar.className = "window-toolbar";
    toolbar.innerHTML = `
      <button class="btn-add btn-window">➕ Добавить</button>
      <button class="btn-edit btn-window" disabled>✏️ Редактировать</button>
      <button class="btn-delete btn-window" disabled>🗑️ Удалить</button>
      <button class="btn-approve btn-window" disabled>✅ Провести</button>
      <button class="btn-related btn-window" disabled>🔗 Ввести на основании</button>
      <button class="btn-refresh btn-window">🔄 Обновить</button>
    `;
    content.appendChild(toolbar);

    // Table container
    const tableContainer = document.createElement("div");
    tableContainer.className = "table-container";
    const table = this.createTable();
    tableContainer.appendChild(table);
    content.appendChild(tableContainer);

    windowDiv.appendChild(header);
    windowDiv.appendChild(content);
    this.parentContainer.appendChild(windowDiv);
    this.element = windowDiv;

    // Initialize ItemWindow
    this.initItemWindow();

    this.attachEvents();
    this.makeDraggable();
    this.makeResizable();
    this.bringToFront();

    return windowDiv;
  }

  // Initialize ItemWindow instance
  initItemWindow() {
    this.itemWindow = new ItemWindow({
      fields: this.itemFields,
      itemTitle: this.itemTitle,
      onSave: async (newItem) => {
        this.data.push(newItem);
        if (this.onSave) {
          await this.onSave(newItem);
        }
        this.refreshData();
      },
      onEdit: async (editedItem) => {
        const index = this.data.findIndex(
          (item) => (item.id || item.id) === editedItem.id,
        );
        if (index !== -1) {
          this.data[index] = { ...this.data[index], ...editedItem };
          if (this.onEdit) {
            await this.onEdit(this.data[index]);
          }
        }
        this.refreshData();
      },
      onAccept: async (acceptItem) => {
        const index = this.data.findIndex(
          (item) => (item.id || item.id) === acceptItem.id,
        );
        if (index !== -1) {
          this.data[index] = { ...this.data[index], ...acceptItem };
          if (this.onAccept) {
            await this.onAccept(this.data[index]);
          }
        }
        this.refreshData();
      },
      parentWindow: this,
      systemObjectGroupId: this.systemObjectGroupId,
    });
  }

  // Create data table
  createTable() {
    const table = document.createElement("table");
    table.className = "data-table";

    // Create header
    const thead = document.createElement("thead");
    const headerRow = document.createElement("tr");

    // Add checkbox column for selection
    const selectTh = document.createElement("th");
    selectTh.innerHTML = '<input type="checkbox" class="select-all">';
    selectTh.style.width = "40px";
    headerRow.appendChild(selectTh);

    // Add data columns
    this.columns.forEach((col) => {
      const th = document.createElement("th");
      th.textContent = col.label;
      if (col.width) th.style.width = col.width;
      headerRow.appendChild(th);
    });

    thead.appendChild(headerRow);
    table.appendChild(thead);

    // Create body
    const tbody = document.createElement("tbody");
    this.renderTableRows(tbody);
    table.appendChild(tbody);

    return table;
  }

  // Render table rows
  async renderTableRows(tbody) {
    tbody.innerHTML = "";

    if (this.data.length === 0) {
      const emptyRow = document.createElement("tr");
      emptyRow.className = "empty-row";
      const emptyCell = document.createElement("td");
      emptyCell.colSpan = this.columns.length + 1;
      emptyCell.textContent = "Нет данных";
      emptyCell.style.textAlign = "center";
      emptyCell.style.padding = "40px";
      emptyRow.appendChild(emptyCell);
      tbody.appendChild(emptyRow);
      return;
    }

    for (const item of this.data) {
      const row = document.createElement("tr");
      row.dataset.id = item.id;

      // Checkbox cell
      const selectCell = document.createElement("td");
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.className = "row-select";
      checkbox.dataset.id = item.id;
      selectCell.appendChild(checkbox);
      row.appendChild(selectCell);

      // Data cells
      for (const col of this.columns) {
        const cell = document.createElement("td");

        if (col.field === "status") {
          cell.classList.add("status-cell");
          cell.setAttribute("data-value", item[col.field]);
          cell.textContent = ""; // Clear text content
        } else if (col.end_point) {
          // Асинхронная загрузка связанных данных
          try {
            const response = await fetch(
              `/api/${col.end_point}/${item[col.field]}`,
            );
            const data = await response.json();
            cell.textContent = data.name || data.label || "-";
          } catch (error) {
            cell.textContent = "-";
          }
        } else {
          cell.textContent = item[col.field] || "-";
        }

        row.appendChild(cell);
      }

      // Double-click to edit
      row.addEventListener("dblclick", () => this.editItem(item));

      tbody.appendChild(row);
    }
  }

  // Attach event listeners
  attachEvents() {
    const toolbar = this.element.querySelector(".window-toolbar");
    const addBtn = toolbar.querySelector(".btn-add");
    const editBtn = toolbar.querySelector(".btn-edit");
    const deleteBtn = toolbar.querySelector(".btn-delete");
    const approveBtn = toolbar.querySelector(".btn-approve");
    const relatedBtn = toolbar.querySelector(".btn-related");
    const refreshBtn = toolbar.querySelector(".btn-refresh");

    addBtn.addEventListener("click", () => this.showForm());
    editBtn.addEventListener("click", () => this.editSelected());
    deleteBtn.addEventListener("click", () => this.deleteSelected());
    approveBtn.addEventListener("click", () => this.approveSelected());
    relatedBtn.addEventListener("click", () => this.relatedSelected());
    refreshBtn.addEventListener("click", () => this.refreshData());

    // Window controls
    const controls = this.element.querySelector(".window-controls");
    const minimizeBtn = controls.querySelector(".window-minimize");
    const maximizeBtn = controls.querySelector(".window-maximize");
    const closeBtn = controls.querySelector(".window-close");

    minimizeBtn.addEventListener("click", () => this.minimize());
    maximizeBtn.addEventListener("click", () => this.maximize());
    closeBtn.addEventListener("click", () => this.close());

    // Select all checkbox
    const selectAll = this.element.querySelector(".select-all");
    if (selectAll) {
      selectAll.addEventListener("change", (e) =>
        this.selectAllRows(e.target.checked),
      );
    }
  }

  // Show form for add
  showForm() {
    if (this.itemWindow) {
      this.itemWindow.showForm(null, this.element);
    }
  }

  // Edit selected item
  editSelected() {
    const selected = this.getSelectedRows();
    if (selected.length !== 1) {
      alert("Пожалуйста, выберите одну запись для редактирования");
      return;
    }

    const item = this.data.find((d) => d.id === selected[0]);
    if (item && this.itemWindow) {
      this.itemWindow.editItem(item, this.element);
    }
  }

  // Edit item by item object
  editItem(item) {
    if (item && this.itemWindow) {
      this.itemWindow.editItem(item, this.element);
    }
  }

  // Delete selected items
  async deleteSelected() {
    const selected = this.getSelectedRows();
    if (selected.length === 0) {
      alert("Пожалуйста, выберите записи для удаления");
      return;
    }

    if (confirm(`Удалить ${selected.length} запись(и)?`)) {
      const deleteItems = this.data.filter((item) =>
        selected.includes(item.id),
      );

      this.data = this.data.filter((item) => !selected.includes(item.id));

      if (this.onDelete) {
        deleteItems.forEach(async (item) => {
          await this.onDelete(item.id);
        });
      }
      this.refreshData();
    }
  }

  // Get selected row IDs
  getSelectedRows() {
    const checkboxes = this.element.querySelectorAll(".row-select:checked");
    return Array.from(checkboxes).map((cb) => {
      const id = cb.dataset.id;
      return isNaN(id) ? id : parseInt(id);
    });
  }

  // Select all rows
  selectAllRows(checked) {
    const checkboxes = this.element.querySelectorAll(".row-select");
    checkboxes.forEach((cb) => (cb.checked = checked));
    this.updateToolbarButtons();
  }

  // Update toolbar buttons state
  updateToolbarButtons() {
    const selectedCount = this.getSelectedRows().length;
    const editBtn = this.element.querySelector(".btn-edit");
    const deleteBtn = this.element.querySelector(".btn-delete");

    if (editBtn) editBtn.disabled = selectedCount !== 1;
    if (deleteBtn) deleteBtn.disabled = selectedCount === 0;
  }

  // Refresh table data
  refreshData() {
    const tbody = this.element.querySelector(".data-table tbody");
    this.renderTableRows(tbody);

    // Reattach row selection events
    const checkboxes = this.element.querySelectorAll(".row-select");
    checkboxes.forEach((cb) => {
      cb.addEventListener("change", () => this.updateToolbarButtons());
    });

    const addBtn = this.element.querySelector(".btn-add");
    const editBtn = this.element.querySelector(".btn-edit");
    const deleteBtn = this.element.querySelector(".btn-delete");
    if (this.systemObjectId > 5 && this.systemObjectId < 12) {
      addBtn.disabled = true;
      editBtn.disabled = true;
      deleteBtn.disabled = true;
    }
    this.updateToolbarButtons();
  }

  // Make window draggable
  makeDraggable() {
    const header = this.element.querySelector(".window-header");

    header.addEventListener("mousedown", (e) => {
      if (e.target.closest(".window-controls")) return;

      this.isDragging = true;
      this.dragStart.x = e.clientX - this.element.offsetLeft;
      this.dragStart.y = e.clientY - this.element.offsetTop;
      this.element.style.cursor = "grabbing";
      this.bringToFront();

      document.addEventListener("mousemove", this.onDrag.bind(this));
      document.addEventListener("mouseup", this.stopDrag.bind(this));
    });
  }

  onDrag(e) {
    if (!this.isDragging) return;

    let newLeft = e.clientX - this.dragStart.x;
    let newTop = e.clientY - this.dragStart.y;

    newLeft = Math.max(
      0,
      Math.min(newLeft, window.innerWidth - this.element.offsetWidth),
    );
    newTop = Math.max(
      0,
      Math.min(newTop, window.innerHeight - this.element.offsetHeight),
    );

    this.element.style.left = `${newLeft}px`;
    this.element.style.top = `${newTop}px`;
  }

  stopDrag() {
    this.isDragging = false;
    this.element.style.cursor = "";
    document.removeEventListener("mousemove", this.onDrag);
    document.removeEventListener("mouseup", this.stopDrag);
  }

  // Make window resizable
  makeResizable() {
    const resizeHandle = document.createElement("div");
    resizeHandle.className = "window-resize-handle";
    this.element.appendChild(resizeHandle);

    let isResizing = false;
    let startX, startY, startWidth, startHeight;

    resizeHandle.addEventListener("mousedown", (e) => {
      isResizing = true;
      startX = e.clientX;
      startY = e.clientY;
      startWidth = this.element.offsetWidth;
      startHeight = this.element.offsetHeight;

      document.addEventListener("mousemove", onMouseMove);
      document.addEventListener("mouseup", onMouseUp);
    });

    const onMouseMove = (e) => {
      if (!isResizing) return;

      const newWidth = Math.max(300, startWidth + (e.clientX - startX));
      const newHeight = Math.max(200, startHeight + (e.clientY - startY));

      this.element.style.width = `${newWidth}px`;
      this.element.style.height = `${newHeight}px`;
    };

    const onMouseUp = () => {
      isResizing = false;
      document.removeEventListener("mousemove", onMouseMove);
      document.removeEventListener("mouseup", onMouseUp);
    };
  }

  // Minimize window
  minimize() {
    this.element.classList.add("minimized");
    setTimeout(() => {
      this.element.style.display = "none";
    }, 300);
  }

  // Maximize window
  maximize() {
    if (this.element.classList.contains("maximized")) {
      this.element.classList.remove("maximized");
      this.element.style.width = `${this.width}px`;
      this.element.style.height = `${this.height}px`;
      this.element.style.left = `${this.left}px`;
      this.element.style.top = `${this.top}px`;
    } else {
      this.element.classList.add("maximized");
      this.element.style.width = "100%";
      this.element.style.height = `calc(100vh - 48px)`;
      this.element.style.left = "0";
      this.element.style.top = "0";
    }
  }

  // Close window
  close() {
    if (this.itemWindow) {
      this.itemWindow.destroy();
    }
    this.element.classList.add("closing");
    setTimeout(() => {
      this.element.remove();
      if (this.onClose) this.onClose();
    }, 300);
  }

  // Bring window to front
  bringToFront() {
    const windows = document.querySelectorAll(".desktop-window");
    let maxZIndex = 0;
    windows.forEach((win) => {
      const zIndex = parseInt(win.style.zIndex);
      if (zIndex > maxZIndex) maxZIndex = zIndex;
    });
    this.element.style.zIndex = maxZIndex + 1;
  }

  getHighestZIndex() {
    const windows = document.querySelectorAll(".desktop-window");
    let maxZIndex = 1000;
    windows.forEach((win) => {
      const zIndex = parseInt(win.style.zIndex);
      if (zIndex > maxZIndex) maxZIndex = zIndex;
    });
    return maxZIndex;
  }

  escapeHtml(text) {
    const div = document.createElement("div");
    div.textContent = text;
    return div.innerHTML;
  }
}
// Export for use
if (typeof module !== "undefined" && module.exports) {
  module.exports = DesktopWindow;
}
