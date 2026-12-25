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
      done: "done",
      stopped: "stopped by step limit"
    },
    ru: {
      brand: "АРЭС — веб-чат",
      newSession: "Новая сессия",
      sessions: "Сессии",
      knowledge: "Знания",
      projects: "Проекты",
      placeholder: "Введите сообщение… (Enter — отправить, Shift+Enter — перенос)",
      send: "Отправить",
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
      done: "готово",
      stopped: "остановлено по лимиту шагов"
    }
  };

  var state = {
    lang: "en",
    t: DICT.en,
    sessions: [],
    currentId: null,
    running: false,
    streaming: {}
  };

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
    $("chat-header").textContent = t.selectSession;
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

  function api(path, options) {
    return fetch(path, options || {}).then(function (resp) {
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
      list.appendChild(el("div", "status", state.t.noSessions));
      return;
    }
    state.sessions.forEach(function (s) {
      var item = el("div", "item" + (s.id === state.currentId ? " active" : ""));
      item.appendChild(el("span", "", s.title || state.t.untitled));
      item.appendChild(el("span", "sub", s.role + " · " + s.id));
      item.addEventListener("click", function () { selectSession(s.id); });
      list.appendChild(item);
    });
  }

  function loadSessions() {
    return api("/api/sessions").then(function (data) {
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
        addMessage("user", state.t.you, m.content);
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

  function selectSession(id) {
    return api("/api/sessions/" + encodeURIComponent(id)).then(function (data) {
      if (!data || !data.session) { return; }
      state.currentId = data.session.id;
      $("chat-header").textContent = data.session.title + " · " + data.session.id + " · " + data.session.role;
      renderStoredMessages(data.messages);
      renderSessions();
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
        $("chat-header").textContent = data.session.title + " · " + data.session.id;
        clearStreaming();
        $("messages").textContent = "";
        renderSessions();
        return data.session;
      }
    }).catch(function (err) { showError(err.message); });
  }

  function setRunning(running) {
    state.running = running;
    $("input").disabled = running;
    $("send").disabled = running;
    $("new-session").disabled = running;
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
    if (!text) { return; }
    clearError();
    var ensureSession = state.currentId ? Promise.resolve({ id: state.currentId }) : createSession();
    ensureSession.then(function (session) {
      if (!session || !session.id) { return; }
      input.value = "";
      addMessage("user", state.t.you, text);
      setRunning(true);
      var statusNode = addMessage("tool", state.t.working, "");
      return fetch("/api/sessions/" + encodeURIComponent(session.id) + "/messages", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ text: text })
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
    });

    $("new-session").addEventListener("click", function () {
      clearError();
      createSession().then(function () { $("input").focus(); });
    });
    $("send").addEventListener("click", sendMessage);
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
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
