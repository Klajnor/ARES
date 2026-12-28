/* ARES web UI — no CDN, no innerHTML with data (textContent only). */
(function () {
  "use strict";

  var DICT = {
    en: {
      brand: "ARES — web chat",
      newSession: "New session",
      sessions: "Sessions",
      knowledge: "Knowledge",
      projects: "Projects",
      placeholder: "Type a message… (Enter — send, Shift+Enter — new line)",
      send: "Send",
      attach: "Attach image",
      imageTooMany: "Too many images: max 4",
      imageBadType: "Unsupported image type (png/jpeg/gif/webp only)",
      imageReadFailed: "Failed to read image",
      textRequired: "Type a message first",
      removeImage: "Remove",
      image: "image",
      you: "you",
      working: "Working…",
      noSessions: "No sessions yet.",
      noKnowledge: "Knowledge store is empty.",
      noProjects: "No projects registered.",
      error: "Error",
      untitled: "New session",
      selectSession: "Select or create a session, then type a message.",
      tool: "tool",
      delegate: "delegate",
      retry: "retry",
      fallback: "fallback",
      done: "done",
      stopped: "stopped by step limit",
      searchPlaceholder: "Search sessions…",
      rename: "Rename",
      renamePrompt: "New session title:",
      delete: "Delete",
      deleteConfirm: "Delete this session?",
      task: "task",
      project: "project",
      workspaces: "workspaces",
      noSearchResults: "No sessions match the search.",
      settings: "Settings",
      settingsProvider: "Provider",
      settingsModel: "Model",
      settingsThinking: "Thinking",
      thinkingUnset: "not set",
      thinkingMinimal: "minimal",
      thinkingLow: "low",
      thinkingMedium: "medium",
      thinkingHigh: "high",
      thinkingXHigh: "xhigh",
      thinkingMax: "max",
      customModel: "Custom model…"
    },
    ru: {
      brand: "АРЭС — веб-чат",
      newSession: "Новая сессия",
      sessions: "Сессии",
      knowledge: "Знания",
      projects: "Проекты",
      placeholder: "Введите сообщение… (Enter — отправить, Shift+Enter — перенос)",
      send: "Отправить",
      attach: "Прикрепить изображение",
      imageTooMany: "Слишком много изображений: максимум 4",
      imageBadType: "Неподдерживаемый тип изображения (только png/jpeg/gif/webp)",
      imageReadFailed: "Не удалось прочитать изображение",
      textRequired: "Сначала введите сообщение",
      removeImage: "Удалить",
      image: "изображение",
      you: "вы",
      working: "Выполняется…",
      noSessions: "Сессий пока нет.",
      noKnowledge: "Хранилище знаний пусто.",
      noProjects: "Проекты не зарегистрированы.",
      error: "Ошибка",
      untitled: "Новая сессия",
      selectSession: "Выберите или создайте сессию и введите сообщение.",
      tool: "тул",
      delegate: "делегат",
      retry: "повтор",
      fallback: "резерв",
      done: "готово",
      stopped: "остановлено по лимиту шагов",
      searchPlaceholder: "Поиск по сессиям…",
      rename: "Переименовать",
      renamePrompt: "Новый заголовок сессии:",
      delete: "Удалить",
      deleteConfirm: "Удалить эту сессию?",
      task: "задача",
      project: "проект",
      workspaces: "рабочие каталоги",
      noSearchResults: "Нет сессий по запросу.",
      settings: "Настройки",
      settingsProvider: "Провайдер",
      settingsModel: "Модель",
      settingsThinking: "Размышления",
      thinkingUnset: "не задано",
      thinkingMinimal: "minimal",
      thinkingLow: "low",
      thinkingMedium: "medium",
      thinkingHigh: "high",
      thinkingXHigh: "xhigh",
      thinkingMax: "max",
      customModel: "Своя модель…"
    }
  };

  var state = {
    lang: "en",
    t: DICT.en,
    sessions: [],
    currentId: null,
    currentTitle: "",
    query: "",
    settings: null,
    settingsProviderTouched: false,
    running: false,
    streaming: {},
    pendingImages: []
  };
  var searchTimer = null;

  // Токен доступа к API: из ?token= при старте (запоминаем в sessionStorage и
  // убираем из адресной строки) или из ранее сохранённого sessionStorage.
  var authToken = "";
  (function () {
    var token = "";
    try {
      if (window.URLSearchParams) {
        token = new URLSearchParams(window.location.search).get("token") || "";
      } else {
        var m = /[?&]token=([^&]+)/.exec(window.location.search || "");
        token = m ? decodeURIComponent(m[1]) : "";
      }
    } catch (e) { token = ""; }
    token = String(token || "").trim();
    if (token) {
      authToken = token;
      try { window.sessionStorage.setItem("ares_web_token", token); } catch (e) {}
      try {
        window.history.replaceState(null, "", window.location.pathname + window.location.hash);
      } catch (e) {}
    } else {
      try { authToken = window.sessionStorage.getItem("ares_web_token") || ""; } catch (e) { authToken = ""; }
    }
  })();

  function withAuthHeaders(extra) {
    var headers = {};
    var src = extra || {};
    for (var k in src) {
      if (Object.prototype.hasOwnProperty.call(src, k)) { headers[k] = src[k]; }
    }
    if (authToken) { headers.Authorization = "Bearer " + authToken; }
    return headers;
  }

  function $(id) { return document.getElementById(id); }

  function el(tag, cls, text) {
    var node = document.createElement(tag);
    if (cls) { node.className = cls; }
    if (text !== undefined && text !== null) { node.textContent = String(text); }
    return node;
  }

  function shortText(text, max) {
    var s = String(text === undefined || text === null ? "" : text);
    return s.length > max ? s.slice(0, max) + "…" : s;
  }

  function applyI18n() {
    var t = state.t;
    document.documentElement.lang = state.lang;
    document.title = "ARES";
    $("brand").textContent = t.brand;
    $("new-session").textContent = t.newSession;
    $("sessions-title").textContent = t.sessions;
    $("toggle-knowledge").textContent = t.knowledge;
    $("toggle-projects").textContent = t.projects;
    $("input").placeholder = t.placeholder;
    $("send").textContent = t.send;
    $("attach").textContent = t.attach;
    renderAttachments();
    $("session-search").placeholder = t.searchPlaceholder;
    $("session-search").setAttribute("aria-label", t.searchPlaceholder);
    $("rename-session").textContent = t.rename;
    $("delete-session").textContent = t.delete;
    $("toggle-settings").textContent = t.settings;
    $("settings-provider-label").textContent = t.settingsProvider;
    $("settings-model-label").textContent = t.settingsModel;
    $("settings-thinking-label").textContent = t.settingsThinking;
    if (!state.currentId) {
      $("chat-header-text").textContent = t.selectSession;
    }
    if (state.settings) {
      renderSettings(null, null);
    }
  }

  function showError(message) {
    var bar = $("error-bar");
    bar.textContent = message;
    bar.classList.remove("hidden");
  }

  function clearError() {
    var bar = $("error-bar");
    bar.textContent = "";
    bar.classList.add("hidden");
  }

  function scrollBottom() {
    var box = $("messages");
    box.scrollTop = box.scrollHeight;
  }

  function addMessage(roleClass, roleLabel, text, extraClass) {
    var box = $("messages");
    var node = el("div", "msg " + roleClass + (extraClass ? " " + extraClass : ""));
    node.appendChild(el("span", "role", roleLabel));
    node.appendChild(document.createTextNode(String(text === undefined || text === null ? "" : text)));
    box.appendChild(node);
    scrollBottom();
    return node;
  }

  function renderAttachments() {
    var box = $("attachments");
    box.textContent = "";
    if (!state.pendingImages.length) {
      box.classList.add("hidden");
      return;
    }
    box.classList.remove("hidden");
    state.pendingImages.forEach(function (img, idx) {
      var chip = el("div", "attachment-chip");
      chip.appendChild(el("span", "", img.name));
      var remove = el("button", "btn", state.t.removeImage);
      remove.type = "button";
      remove.addEventListener("click", function () {
        state.pendingImages.splice(idx, 1);
        renderAttachments();
      });
      chip.appendChild(remove);
      box.appendChild(chip);
    });
  }

  function readImageFile(file) {
    return new Promise(function (resolve, reject) {
      var reader = new FileReader();
      reader.onload = function () {
        var url = String(reader.result || "");
        var comma = url.indexOf(",");
        var media = file.type || "";
        var semi = url.indexOf(";");
        if (url.indexOf("data:") === 0 && semi > 5) { media = url.slice(5, semi); }
        if (comma < 0 || !media) { reject(new Error(state.t.imageReadFailed)); return; }
        resolve({ name: file.name || "image", media_type: media, data: url.slice(comma + 1) });
      };
      reader.onerror = function () { reject(new Error(state.t.imageReadFailed)); };
      reader.readAsDataURL(file);
    });
  }

  function onImageFiles(e) {
    var files = e.target.files ? Array.prototype.slice.call(e.target.files) : [];
    if (!files.length) { return; }
    var allowed = ["image/png", "image/jpeg", "image/gif", "image/webp"];
    var accepted = [];
    var badType = false, tooMany = false;
    for (var i = 0; i < files.length; i++) {
      if (allowed.indexOf(files[i].type) < 0) { badType = true; continue; }
      if (state.pendingImages.length + accepted.length >= 4) { tooMany = true; break; }
      accepted.push(files[i]);
    }
    e.target.value = "";
    if (badType) { showError(state.t.imageBadType); }
    if (tooMany) { showError(state.t.imageTooMany); }
    if (!accepted.length) { return; }
    Promise.all(accepted.map(readImageFile)).then(function (items) {
      for (var j = 0; j < items.length; j++) { state.pendingImages.push(items[j]); }
      renderAttachments();
    }).catch(function (err) { showError(err.message); });
  }

  function api(path, options) {
    var opts = {};
    for (var k in (options || {})) {
      if (Object.prototype.hasOwnProperty.call(options, k)) { opts[k] = options[k]; }
    }
    opts.headers = withAuthHeaders(options && options.headers);
    return fetch(path, opts).then(function (resp) {
      return resp.text().then(function (body) {
        var data = null;
        try { data = body ? JSON.parse(body) : null; } catch (e) { data = null; }
        if (!resp.ok) {
          var msg = data && data.error ? data.error : ("HTTP " + resp.status);
          throw new Error(msg);
        }
        return data;
      });
    });
  }

  function renderSessions() {
    var list = $("session-list");
    list.textContent = "";
    if (!state.sessions.length) {
      list.appendChild(el("div", "status", state.query ? state.t.noSearchResults : state.t.noSessions));
      return;
    }
    state.sessions.forEach(function (s) {
      var item = el("div", "item" + (s.id === state.currentId ? " active" : ""));
      item.appendChild(el("span", "", s.title || state.t.untitled));
      item.appendChild(el("span", "sub", s.role + " · " + s.id));
      var links = [];
      if (s.projects && s.projects.length) { links.push(state.t.project + ": " + s.projects.join(", ")); }
      else if (s.project) { links.push(state.t.project + ": " + s.project); }
      if (s.task_id) { links.push(state.t.task + ": " + s.task_id); }
      if (s.workspaces && s.workspaces.length) { links.push(state.t.workspaces + ": " + s.workspaces.length); }
      if (links.length) { item.appendChild(el("span", "sub", links.join(" · "))); }
      item.addEventListener("click", function () { selectSession(s.id); });
      list.appendChild(item);
    });
  }

  function loadSessions() {
    var url = "/api/sessions" + (state.query ? "?q=" + encodeURIComponent(state.query) : "");
    return api(url).then(function (data) {
      state.sessions = (data && data.sessions) || [];
      renderSessions();
    }).catch(function (err) { showError(err.message); });
  }

  function clearStreaming() {
    state.streaming = {};
  }

  // Следующий шаг/событие тула начинает новый bubble ассистента; текст старого оставляем как есть.
  function endStreaming(role) {
    delete state.streaming[role];
  }

  function renderStoredMessages(messages) {
    clearStreaming();
    var box = $("messages");
    box.textContent = "";
    (messages || []).forEach(function (m) {
      if (m.role === "user") {
        var userText = m.content || "";
        (m.images || []).forEach(function () { userText += "\n[" + state.t.image + "]"; });
        addMessage("user", state.t.you, userText);
      } else if (m.role === "assistant") {
        if (m.content) { addMessage("assistant", "assistant", m.content); }
        (m.tool_calls || []).forEach(function (call) {
          addMessage("tool", state.t.tool + " " + (call.function ? call.function.name : ""), shortText(call.function ? call.function.arguments : "", 400));
        });
      } else if (m.role === "tool") {
        addMessage("tool", state.t.tool, shortText(m.content, 600));
      }
    });
    scrollBottom();
  }

  function renderMeta(data) {
    var meta = $("chat-meta");
    meta.textContent = "";
    var parts = [];
    if (data.task) {
      parts.push(state.t.task + ": " + (data.task.title || data.task.id) + (data.task.status ? " (" + data.task.status + ")" : ""));
    }
    if (data.effective_projects && data.effective_projects.length) {
      parts.push(state.t.project + ": " + data.effective_projects.join(", "));
    }
    if (data.effective_workspaces && data.effective_workspaces.length) {
      parts.push(state.t.workspaces + ": " + data.effective_workspaces.join(", "));
    }
    if (!parts.length) {
      meta.classList.add("hidden");
      return;
    }
    meta.textContent = parts.join(" · ");
    meta.classList.remove("hidden");
  }

  function selectSession(id) {
    return api("/api/sessions/" + encodeURIComponent(id)).then(function (data) {
      if (!data || !data.session) { return; }
      state.currentId = data.session.id;
      state.currentTitle = data.session.title || "";
      state.pendingImages = [];
      renderAttachments();
      $("chat-header-text").textContent = data.session.title + " · " + data.session.id + " · " + data.session.role;
      $("chat-actions").classList.remove("hidden");
      renderMeta(data);
      renderStoredMessages(data.messages);
      renderSessions();
      loadSettings();
    }).catch(function (err) { showError(err.message); });
  }

  function createSession() {
    return api("/api/sessions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({})
    }).then(function (data) {
      if (data && data.session) {
        state.sessions.unshift(data.session);
        state.currentId = data.session.id;
        state.currentTitle = data.session.title || "";
        $("chat-header-text").textContent = data.session.title + " · " + data.session.id;
        $("chat-actions").classList.add("hidden");
        $("chat-meta").classList.add("hidden");
        clearStreaming();
        state.pendingImages = [];
        renderAttachments();
        $("messages").textContent = "";
        renderSessions();
        if (state.query) { loadSessions(); }
        return data.session;
      }
    }).catch(function (err) { showError(err.message); });
  }

  function renameCurrentSession() {
    if (!state.currentId) { return; }
    var title = window.prompt(state.t.renamePrompt, state.currentTitle);
    if (title === null) { return; }
    title = title.trim();
    if (!title) { return; }
    clearError();
    api("/api/sessions/" + encodeURIComponent(state.currentId), {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title: title })
    }).then(function (data) {
      if (!data || !data.session) { return; }
      var updated = data.session;
      state.currentTitle = updated.title || "";
      for (var i = 0; i < state.sessions.length; i++) {
        if (state.sessions[i].id === updated.id) { state.sessions[i] = updated; break; }
      }
      $("chat-header-text").textContent = updated.title + " · " + updated.id + " · " + updated.role;
      renderSessions();
      if (state.query) { loadSessions(); }
    }).catch(function (err) { showError(err.message); });
  }

  function deleteCurrentSession() {
    if (!state.currentId) { return; }
    if (!window.confirm(state.t.deleteConfirm)) { return; }
    clearError();
    api("/api/sessions/" + encodeURIComponent(state.currentId), { method: "DELETE" }).then(function () {
      state.currentId = null;
      state.currentTitle = "";
      clearStreaming();
      $("messages").textContent = "";
      $("chat-header-text").textContent = state.t.selectSession;
      $("chat-actions").classList.add("hidden");
      $("chat-meta").classList.add("hidden");
      loadSessions();
    }).catch(function (err) { showError(err.message); });
  }

  function setRunning(running) {
    state.running = running;
    $("input").disabled = running;
    $("send").disabled = running;
    $("attach").disabled = running;
    $("new-session").disabled = running;
    $("rename-session").disabled = running;
    $("delete-session").disabled = running;
    $("settings-provider").disabled = running;
    $("settings-model").disabled = running;
    $("settings-thinking").disabled = running;
    $("toggle-settings").disabled = running;
  }

  function handleEvent(ev) {
    if (!ev || !ev.type) { return; }
    var role = ev.role || "";
    if (ev.type === "assistant_delta") {
      var textNode = state.streaming[role];
      if (!textNode) {
        textNode = addMessage("assistant", role, "").lastChild;
        state.streaming[role] = textNode;
      }
      textNode.appendData(String(ev.text === undefined || ev.text === null ? "" : ev.text));
      scrollBottom();
    } else if (ev.type === "assistant_text") {
      var streamNode = state.streaming[role];
      if (streamNode) {
        streamNode.nodeValue = String(ev.text === undefined || ev.text === null ? "" : ev.text);
        delete state.streaming[role];
        scrollBottom();
      } else {
        addMessage("assistant", role, ev.text);
      }
    } else if (ev.type === "tool_start") {
      endStreaming(role);
      addMessage("tool", state.t.tool + " [" + role + "] → " + ev.name, shortText(JSON.stringify(ev.arguments || {}), 400));
    } else if (ev.type === "tool_result") {
      endStreaming(role);
      addMessage("tool", state.t.tool + " [" + role + "] ↳ " + ev.name, shortText(ev.result, 600));
    } else if (ev.type === "subagent_start") {
      addMessage("tool delegate", state.t.delegate + " [" + role + "] → " + ev.agent, ev.description + " (session " + ev.session_id + ")");
    } else if (ev.type === "subagent_end") {
      var status = ev.ok ? (ev.stop_reason === "max_steps" ? state.t.stopped : state.t.done) : (state.t.error + ": " + (ev.error || ""));
      addMessage("tool delegate", state.t.delegate + " [" + role + "] ⇠ " + ev.agent, status);
    } else if (ev.type === "retry") {
      endStreaming(role);
      addMessage("tool", state.t.retry + " [" + role + "]" + (ev.attempt ? " #" + ev.attempt : ""), shortText(ev.message || "", 400));
    } else if (ev.type === "fallback") {
      endStreaming(role);
      addMessage("tool", state.t.fallback + " [" + role + "]", shortText(ev.message || "", 400));
    } else if (ev.type === "error") {
      endStreaming(role);
      addMessage("error", state.t.error, ev.message);
    } else if (ev.type === "done") {
      clearStreaming();
      var label = ev.stop_reason === "max_steps" ? state.t.stopped : state.t.done;
      addMessage("tool", "[" + role + "] " + label, "steps: " + ev.steps);
    }
  }

  function readSSE(resp) {
    if (!resp.body || !resp.body.getReader) {
      return resp.text().then(function (text) {
        text.split("\n\n").forEach(function (chunk) {
          var line = chunk.trim();
          if (line.indexOf("data: ") === 0) {
            try { handleEvent(JSON.parse(line.slice(6))); } catch (e) { /* ignore */ }
          }
        });
      });
    }
    var reader = resp.body.getReader();
    var decoder = new TextDecoder("utf-8");
    var buffer = "";
    function pump() {
      return reader.read().then(function (result) {
        if (result.done) { return; }
        buffer += decoder.decode(result.value, { stream: true }).replace(/\r\n/g, "\n");
        var parts = buffer.split("\n\n");
        buffer = parts.pop();
        parts.forEach(function (chunk) {
          chunk.split("\n").forEach(function (line) {
            if (line.indexOf("data: ") === 0) {
              try { handleEvent(JSON.parse(line.slice(6))); } catch (e) { /* ignore */ }
            }
          });
        });
        return pump();
      });
    }
    return pump();
  }

  function sendMessage() {
    if (state.running) { return; }
    var input = $("input");
    var text = input.value.trim();
    if (!text) {
      if (state.pendingImages.length) { showError(state.t.textRequired); }
      return;
    }
    clearError();
    var images = state.pendingImages.slice();
    var ensureSession = state.currentId ? Promise.resolve({ id: state.currentId }) : createSession();
    ensureSession.then(function (session) {
      if (!session || !session.id) { return; }
      input.value = "";
      state.pendingImages = [];
      renderAttachments();
      var shown = text + images.map(function (p) { return "\n[" + state.t.image + ": " + p.name + "]"; }).join("");
      addMessage("user", state.t.you, shown);
      setRunning(true);
      var statusNode = addMessage("tool", state.t.working, "");
      var payload = { text: text };
      if (images.length) {
        payload.images = images.map(function (p) { return { media_type: p.media_type, data: p.data }; });
      }
      return fetch("/api/sessions/" + encodeURIComponent(session.id) + "/messages", {
        method: "POST",
        headers: withAuthHeaders({ "Content-Type": "application/json" }),
        body: JSON.stringify(payload)
      }).then(function (resp) {
        if (!resp.ok) {
          return resp.text().then(function (body) {
            var msg = "HTTP " + resp.status;
            try { var data = JSON.parse(body); if (data && data.error) { msg = data.error; } } catch (e) { /* ignore */ }
            throw new Error(msg);
          });
        }
        return readSSE(resp);
      }).then(function () {
        if (statusNode && statusNode.parentNode) { statusNode.parentNode.removeChild(statusNode); }
      }).catch(function (err) {
        if (statusNode && statusNode.parentNode) { statusNode.parentNode.removeChild(statusNode); }
        if (images.length) {
          state.pendingImages = images.slice();
          renderAttachments();
        }
        showError(err.message);
      }).then(function () {
        clearStreaming();
        setRunning(false);
        input.focus();
        loadSessions();
      });
    });
  }

  function loadKnowledge() {
    var list = $("knowledge-list");
    api("/api/knowledge").then(function (data) {
      var notes = (data && data.notes) || [];
      list.textContent = "";
      if (!notes.length) { list.appendChild(el("div", "status", state.t.noKnowledge)); return; }
      notes.forEach(function (n) {
        var item = el("div", "item");
        item.appendChild(el("span", "", n.title || n.id));
        item.appendChild(el("span", "sub", n.id + (n.tags && n.tags.length ? " · " + n.tags.join(", ") : "")));
        item.addEventListener("click", function () {
          api("/api/knowledge/" + encodeURIComponent(n.id)).then(function (note) {
            var box = $("knowledge-content");
            box.textContent = "# " + note.title + " (" + note.id + ")\n" + (note.content || "");
            box.classList.remove("hidden");
          }).catch(function (err) { showError(err.message); });
        });
        list.appendChild(item);
      });
    }).catch(function (err) { showError(err.message); });
  }

  function loadProjects() {
    var list = $("projects-list");
    api("/api/projects").then(function (data) {
      var projects = (data && data.projects) || [];
      list.textContent = "";
      if (!projects.length) { list.appendChild(el("div", "status", state.t.noProjects)); return; }
      projects.forEach(function (p) {
        var item = el("div", "item");
        item.appendChild(el("span", "", p.name));
        item.appendChild(el("span", "sub", (p.paths || []).join("; ")));
        if (p.description) { item.appendChild(el("span", "sub", p.description)); }
        list.appendChild(item);
      });
    }).catch(function (err) { showError(err.message); });
  }

  function thinkingLabel(level) {
    if (level === "minimal") { return state.t.thinkingMinimal; }
    if (level === "low") { return state.t.thinkingLow; }
    if (level === "medium") { return state.t.thinkingMedium; }
    if (level === "high") { return state.t.thinkingHigh; }
    if (level === "xhigh") { return state.t.thinkingXHigh; }
    if (level === "max") { return state.t.thinkingMax; }
    return state.t.thinkingUnset;
  }

  function newOption(value, label) {
    var opt = document.createElement("option");
    opt.value = value;
    opt.textContent = label;
    return opt;
  }

  function settingsProviderById(id) {
    var list = (state.settings && state.settings.providers) || [];
    for (var i = 0; i < list.length; i++) {
      if (list[i].id === id) { return list[i]; }
    }
    return null;
  }

  function providerIsCurrent(p) {
    var data = state.settings;
    if (!data || !p) { return false; }
    if (data.preset_id) { return p.id === data.preset_id; }
    return p.api === data.provider && !!data.base_url && p.base_url === data.base_url;
  }

  function populateSettingsModels(provider, selectedModel) {
    var sel = $("settings-model");
    sel.textContent = "";
    if (!provider) { return; }
    var models = provider.models || [];
    var ids = {};
    var cur = (state.settings && state.settings.model) || "";
    var i;
    for (i = 0; i < models.length; i++) {
      ids[models[i].id] = true;
      sel.appendChild(newOption(models[i].id, models[i].id + (models[i].desc ? " — " + models[i].desc : "")));
    }
    if (cur && !ids[cur]) {
      ids[cur] = true;
      sel.appendChild(newOption(cur, cur));
    }
    sel.appendChild(newOption("__custom", state.t.customModel));
    var values = [];
    for (i = 0; i < sel.options.length; i++) { values.push(sel.options[i].value); }
    function has(v) { return !!v && values.indexOf(v) >= 0; }
    var want;
    if (has(selectedModel)) { want = selectedModel; }
    else if (providerIsCurrent(provider) && has(cur)) { want = cur; }
    else if (has(provider.default_model)) { want = provider.default_model; }
    else if (models.length) { want = models[0].id; }
    else if (has(cur)) { want = cur; }
    else { want = "__custom"; }
    sel.value = want;
  }

  function renderSettings(selectedProviderId, selectedModel) {
    var data = state.settings;
    if (!data) { return; }
    var t = state.t;
    $("settings-current").textContent = data.provider + "/" + data.model + " · " + t.settingsThinking + ": " + thinkingLabel(data.reasoning_effort);
    var provSel = $("settings-provider");
    provSel.textContent = "";
    var list = data.providers || [];
    var i;
    for (i = 0; i < list.length; i++) {
      provSel.appendChild(newOption(list[i].id, list[i].name + " (" + list[i].api + ")"));
    }
    var providerId = selectedProviderId;
    if (!providerId || !settingsProviderById(providerId)) {
      providerId = "";
      if (data.preset_id && settingsProviderById(data.preset_id)) { providerId = data.preset_id; }
      if (!providerId) {
        for (i = 0; i < list.length; i++) {
          if (list[i].api === data.provider && data.base_url && list[i].base_url === data.base_url) {
            providerId = list[i].id;
            break;
          }
        }
      }
    }
    if (!providerId) {
      for (i = 0; i < list.length; i++) {
        if (list[i].api === data.provider) { providerId = list[i].id; break; }
      }
    }
    if (!providerId && list.length) { providerId = list[0].id; }
    if (providerId) { provSel.value = providerId; }
    populateSettingsModels(settingsProviderById(providerId), selectedModel);
    var thinkSel = $("settings-thinking");
    thinkSel.textContent = "";
    thinkSel.appendChild(newOption("", t.thinkingUnset));
    thinkSel.appendChild(newOption("minimal", t.thinkingMinimal));
    thinkSel.appendChild(newOption("low", t.thinkingLow));
    thinkSel.appendChild(newOption("medium", t.thinkingMedium));
    thinkSel.appendChild(newOption("high", t.thinkingHigh));
    thinkSel.appendChild(newOption("xhigh", t.thinkingXHigh));
    thinkSel.appendChild(newOption("max", t.thinkingMax));
    thinkSel.value = data.reasoning_effort || "";
  }

  function loadSettings() {
    return api("/api/settings").then(function (data) {
      state.settings = data;
      state.settingsProviderTouched = false;
      renderSettings(null, null);
      if (data && data.models_error) { showError(data.models_error); }
    }).catch(function (err) { showError(err.message); });
  }

  function saveSettings(payload) {
    var body = { session_id: state.currentId || "" };
    for (var k in payload) {
      if (Object.prototype.hasOwnProperty.call(payload, k)) { body[k] = payload[k]; }
    }
    clearError();
    return api("/api/settings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    }).then(function (data) {
      state.settings = data;
      state.settingsProviderTouched = false;
      renderSettings(null, null);
      if (data && data.models_error) { showError(data.models_error); }
    }).catch(function (err) {
      showError(err.message);
      loadSettings();
    });
  }

  function onSettingsProviderChange() {
    state.settingsProviderTouched = true;
    populateSettingsModels(settingsProviderById($("settings-provider").value), null);
  }

  function onSettingsModelChange() {
    var value = $("settings-model").value;
    var provider = settingsProviderById($("settings-provider").value);
    if (value === "__custom") {
      var cur = (state.settings && state.settings.model) || "";
      var custom = window.prompt(state.t.settingsModel, cur);
      if (custom === null) { renderSettings($("settings-provider").value, null); return; }
      custom = custom.trim();
      if (!custom) { renderSettings($("settings-provider").value, null); return; }
      value = custom;
    }
    if (!value) { return; }
    // Пресет резолвит provider/base_url на сервере (никаких замаскированных URL обратно).
    // Если текущий endpoint не совпал ни с одним пресетом (custom base URL) и провайдер
    // вручную не меняли — шлём только модель, чтобы сервер не переписал ARES_BASE_URL.
    var payload = { model: value };
    if (!(state.settings && state.settings.preset_id === "" && !state.settingsProviderTouched) && provider) {
      payload.preset = provider.id;
    }
    saveSettings(payload);
  }

  function onSettingsThinkingChange() {
    saveSettings({ reasoning_effort: $("settings-thinking").value });
  }

  function init() {
    api("/api/health").then(function (health) {
      state.lang = health && health.lang === "ru" ? "ru" : "en";
      state.t = DICT[state.lang] || DICT.en;
      applyI18n();
    }).catch(function () {
      state.lang = "en";
      state.t = DICT.en;
      applyI18n();
    }).then(function () {
      loadSessions();
      loadKnowledge();
      loadProjects();
      loadSettings();
    });

    $("new-session").addEventListener("click", function () {
      clearError();
      createSession().then(function () { $("input").focus(); });
    });
    $("send").addEventListener("click", sendMessage);
    $("attach").addEventListener("click", function () { $("image-input").click(); });
    $("image-input").addEventListener("change", onImageFiles);
    $("rename-session").addEventListener("click", renameCurrentSession);
    $("delete-session").addEventListener("click", deleteCurrentSession);
    $("session-search").addEventListener("input", function (e) {
      state.query = e.target.value.trim();
      if (searchTimer) { clearTimeout(searchTimer); }
      searchTimer = setTimeout(function () { clearError(); loadSessions(); }, 250);
    });
    $("input").addEventListener("keydown", function (e) {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        sendMessage();
      }
    });
    $("toggle-knowledge").addEventListener("click", function () {
      $("knowledge-list").classList.toggle("hidden");
      $("knowledge-content").classList.add("hidden");
    });
    $("toggle-projects").addEventListener("click", function () {
      $("projects-list").classList.toggle("hidden");
    });
    $("toggle-settings").addEventListener("click", function () {
      $("settings-panel").classList.toggle("hidden");
    });
    $("settings-provider").addEventListener("change", onSettingsProviderChange);
    $("settings-model").addEventListener("change", onSettingsModelChange);
    $("settings-thinking").addEventListener("change", onSettingsThinkingChange);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
