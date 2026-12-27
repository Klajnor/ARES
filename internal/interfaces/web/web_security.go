package web

import (
	"crypto/subtle"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// isLoopbackBindHost сообщает, что bind-хост ограничен петлёй (или пуст → 127.0.0.1 по умолчанию).
func isLoopbackBindHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(strings.Trim(host, "[]")))
	if h == "" || h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// requestHostname выделяет хост из заголовка Host (без порта и скобок IPv6).
func requestHostname(rawHost string) string {
	if h, _, err := net.SplitHostPort(rawHost); err == nil {
		return strings.ToLower(strings.Trim(h, "[]"))
	}
	return strings.ToLower(strings.Trim(strings.TrimSpace(rawHost), "[]"))
}

// resolveWebToken выбирает токен доступа к API: явный env-токен имеет приоритет;
// при не-loopback бинде и пустом env генерируется случайный 32-байтный hex-токен.
func resolveWebToken(isLoopback bool, envToken string, randReader io.Reader) (string, error) {
	tok := strings.TrimSpace(envToken)
	if tok != "" || isLoopback {
		return tok, nil
	}
	buf := make([]byte, 32)
	if _, err := io.ReadFull(randReader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// bearerToken извлекает токен из заголовка Authorization: Bearer <token>.
func bearerToken(header string) string {
	parts := strings.Fields(header)
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

// checkRequestSecurity проверяет Host (защита от DNS rebinding на loopback-бинде),
// Origin (защита от CSRF для всех биндов) и Bearer-токен для /api/*.
// Возвращает false, если ответ уже записан (403/401).
func (s *Server) checkRequestSecurity(w http.ResponseWriter, r *http.Request) bool {
	if s.bindLoopback {
		if !isLoopbackBindHost(requestHostname(r.Host)) {
			s.writeError(w, http.StatusForbidden, s.tr("web.error.forbiddenHost"))
			return false
		}
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, r.Host) {
			s.writeError(w, http.StatusForbidden, s.tr("web.error.forbiddenOrigin"))
			return false
		}
	}
	if strings.HasPrefix(r.URL.Path, "/api/") && s.token != "" {
		got := bearerToken(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeError(w, http.StatusUnauthorized, s.tr("web.error.unauthorized"))
			return false
		}
	}
	return true
}
