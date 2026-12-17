//go:build integration

package httpapi_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestActivityHTTPAPIOriginNoStoreAndProjectionIsolation(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var otpKey, rlKey [32]byte
	_, _ = rand.Read(otpKey[:])
	_, _ = rand.Read(rlKey[:])
	cfg := config.Config{
		Environment:       "test",
		PublicOrigin:      "http://localhost:4112",
		OTPHMACKey:        otpKey[:],
		OTPKeyVersion:     1,
		RateLimitHMACKey:  rlKey[:],
		SessionTTL:        24 * time.Hour,
		DependencyTimeout: 5 * time.Second,
		MaxBodyBytes:      1 << 20,
		Passkeys: config.PasskeyConfig{
			Enabled:               true,
			AuthenticationEnabled: true,
			RPID:                  "localhost",
			RPName:                "XCA HTTP Test",
			RecentOTP:             5 * time.Minute,
		},
	}
	handler, err := httpapi.NewAuthHandler(pool, nil, cfg)
	if err != nil {
		t.Fatal(err)
	}

	// Seed an activity_admin and a regular active member.
	// 准备活动管理员与普通在籍成员账号。
	seed := func(login string, role string) (string, string) {
		var uid string
		if err := pool.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name) VALUES($1,$2,$3) RETURNING id::text`,
			login+"@example.invalid", login, "HTTP "+login).Scan(&uid); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, uid); err != nil {
			t.Fatal(err)
		}
		if role != "" {
			if _, err := pool.Exec(ctx, `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
				VALUES($1,$2,'global','cli','http-test','http integration')`, uid, role); err != nil {
				t.Fatal(err)
			}
		}
		var raw [32]byte
		_, _ = rand.Read(raw[:])
		tok := base64.RawURLEncoding.EncodeToString(raw[:])
		sum := sha256.Sum256([]byte(tok))
		if _, err := pool.Exec(ctx, `INSERT INTO sessions(user_id,session_digest,expires_at,otp_verified_at)
			VALUES($1,$2,now()+interval '1 hour',now())`, uid, sum[:]); err != nil {
			t.Fatal(err)
		}
		return uid, tok
	}
	adminID, adminTok := seed("http-act-admin", "activity_admin")
	memberID, memberTok := seed("http-member", "")

	doReq := func(method, path, token, origin string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "xca_session_dev", Value: token})
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Empty passport MUST serialize items as [] (never null) to match OpenAPI.
	// 新用户没有任何活动参与记录时，活动档案必须返回空数组 [] 而非 null。
	emptyPassport := doReq(http.MethodGet, "/api/v1/account/activities/passport", memberTok, "", nil, nil)
	if emptyPassport.Code != http.StatusOK || !strings.Contains(emptyPassport.Body.String(), `"items":[]`) {
		t.Fatalf("expected empty passport with items:[], got %d %s", emptyPassport.Code, emptyPassport.Body.String())
	}

	now := time.Now().UTC().Truncate(time.Second)
	draft := map[string]any{
		"slug":                 "http-pulse-demo",
		"title":                "HTTP Pulse Demo",
		"summary":              "End-to-end HTTP security check",
		"categories":           []string{"workshop", "tech_talk"},
		"format":               "offline",
		"location":             "Lab 101",
		"starts_at":            now.Add(time.Hour).Format(time.RFC3339),
		"ends_at":              now.Add(3 * time.Hour).Format(time.RFC3339),
		"visibility":           "public",
		"eligibility":          "active_member",
		"online_access_policy": "registered",
	}

	// Cross-origin write must be rejected with 403.
	// 跨源写请求必须返回 403。
	badOrigin := doReq(http.MethodPost, "/api/v1/admin/activities", adminTok, "https://evil.example", draft, nil)
	if badOrigin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad Origin, got %d", badOrigin.Code)
	}

	// Wrong X-XCA-Expected-User must be rejected with 401.
	// 不匹配的 X-XCA-Expected-User 必须返回 401。
	badSubject := doReq(http.MethodPost, "/api/v1/admin/activities", adminTok, cfg.PublicOrigin, draft, map[string]string{
		"X-XCA-Expected-User": "11111111-1111-4111-8111-111111111111",
	})
	if badSubject.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched expected subject, got %d", badSubject.Code)
	}

	// Create and publish activity.
	// 创建并发布活动。
	created := doReq(http.MethodPost, "/api/v1/admin/activities", adminTok, cfg.PublicOrigin, draft, map[string]string{
		"X-XCA-Expected-User": adminID,
	})
	if created.Code != http.StatusCreated || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create failed: status=%d cache=%q body=%s", created.Code, created.Header().Get("Cache-Control"), created.Body.String())
	}
	var detail struct {
		ID          string `json:"id"`
		Version     int64  `json:"version"`
		Checkpoints []struct {
			ID string `json:"id"`
		} `json:"checkpoints"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &detail); err != nil || detail.ID == "" || len(detail.Checkpoints) != 1 {
		t.Fatalf("decode created activity: %v body=%s", err, created.Body.String())
	}
	checkpoints := "/api/v1/admin/activities/" + detail.ID + "/checkpoints"
	checkpoint := map[string]any{
		"kind": "checkpoint", "title": "Workshop", "allow_qr": true, "allow_code": true, "grace_seconds": 30,
	}
	added := doReq(http.MethodPost, checkpoints, adminTok, cfg.PublicOrigin, checkpoint, nil)
	if added.Code != http.StatusCreated || !strings.Contains(added.Body.String(), `"rotation_seconds":30`) {
		t.Fatalf("create checkpoint with omitted interval: %d %s", added.Code, added.Body.String())
	}
	for _, invalid := range []any{nil, 0, 7, 8.5, "8", 121} {
		checkpoint["rotation_seconds"] = invalid
		bad := doReq(http.MethodPost, checkpoints, adminTok, cfg.PublicOrigin, checkpoint, nil)
		if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), `"invalid_request"`) {
			t.Fatalf("rotation_seconds=%#v: expected invalid_request, got %d %s", invalid, bad.Code, bad.Body.String())
		}
	}
	checkpoint["kind"] = "check_in"
	checkpoint["require_registration"] = true
	checkpoint["rotation_seconds"] = 8
	updated := doReq(http.MethodPut, checkpoints+"/"+detail.Checkpoints[0].ID, adminTok, cfg.PublicOrigin, checkpoint, nil)
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), `"rotation_seconds":8`) {
		t.Fatalf("update checkpoint interval: %d %s", updated.Code, updated.Body.String())
	}

	pub := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/publish", adminTok, cfg.PublicOrigin, map[string]any{"version": detail.Version}, nil)
	if pub.Code != http.StatusOK {
		t.Fatalf("publish failed: %d %s", pub.Code, pub.Body.String())
	}

	// Member registers, admin opens Pulse, rotates projection token, projection reads cleanly with ZERO PII, and projection token cannot open/pause Pulse.
	// 成员报名、管理员开启签到并签发只读投影令牌，验证投影不包含隐私信息且无法调用控制接口。
	reg := doReq(http.MethodPost, "/api/v1/activities/"+detail.ID+"/register", memberTok, cfg.PublicOrigin, nil, nil)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", reg.Code, reg.Body.String())
	}
	openPulse := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/pulse/checkpoints/"+detail.Checkpoints[0].ID+"/open", adminTok, cfg.PublicOrigin, nil, nil)
	if openPulse.Code != http.StatusCreated {
		t.Fatalf("open pulse failed: %d %s", openPulse.Code, openPulse.Body.String())
	}
	rot := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/pulse/projection-token", adminTok, cfg.PublicOrigin, nil, nil)
	if rot.Code != http.StatusCreated {
		t.Fatalf("rotate projection token failed: %d %s", rot.Code, rot.Body.String())
	}
	var tokResp struct {
		DisplayToken string `json:"display_token"`
	}
	_ = json.Unmarshal(rot.Body.Bytes(), &tokResp)

	display := doReq(http.MethodGet, "/api/v1/activities/"+detail.ID+"/pulse/display", "", "", nil, map[string]string{
		"X-XCA-Pulse-Display": tokResp.DisplayToken,
	})
	if display.Code != http.StatusOK || !strings.Contains(display.Body.String(), `"categories":["workshop","tech_talk"]`) ||
		strings.Contains(display.Body.String(), "http-member") || strings.Contains(display.Body.String(), "@example.invalid") {
		t.Fatalf("projection display failed or leaked PII: %d %s", display.Code, display.Body.String())
	}
	var projection struct {
		Challenge struct {
			RotationSeconds int       `json:"rotation_seconds"`
			IssuedAt        time.Time `json:"issued_at"`
			ExpiresAt       time.Time `json:"expires_at"`
			GraceUntil      time.Time `json:"grace_until"`
		} `json:"challenge"`
	}
	if err := json.Unmarshal(display.Body.Bytes(), &projection); err != nil {
		t.Fatal(err)
	}
	ch := projection.Challenge
	if ch.RotationSeconds != 8 || ch.ExpiresAt.Sub(ch.IssuedAt) != 8*time.Second || ch.GraceUntil.Sub(ch.ExpiresAt) != 30*time.Second {
		t.Fatalf("unexpected projection challenge timing: %+v", ch)
	}
	// Display token alone must NEVER grant management control.
	// 仅持投影令牌绝不能调用任何签到控制接口。
	pauseWithDisplayOnly := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/pulse/checkpoints/"+detail.Checkpoints[0].ID+"/pause", "", cfg.PublicOrigin, nil, map[string]string{
		"X-XCA-Pulse-Display": tokResp.DisplayToken,
	})
	if pauseWithDisplayOnly.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when attempting control with display token, got %d", pauseWithDisplayOnly.Code)
	}

	// CSV export sets text/csv, no-store, and omits emails.
	// CSV 导出设置 text/csv 与 no-store，且不包含邮箱字段。
	exp := doReq(http.MethodGet, "/api/v1/admin/activities/"+detail.ID+"/export?kind=registrations", adminTok, "", nil, nil)
	if exp.Code != http.StatusOK || !strings.HasPrefix(exp.Header().Get("Content-Type"), "text/csv") || exp.Header().Get("Cache-Control") != "no-store" || strings.Contains(exp.Body.String(), "@example.invalid") {
		t.Fatalf("CSV export response invalid: status=%d ct=%q cache=%q body=%s", exp.Code, exp.Header().Get("Content-Type"), exp.Header().Get("Cache-Control"), exp.Body.String())
	}

	// Manual check-in HTTP contract: missing is_late MUST return 400 (no implicit downgrade to false), and tampering is_late after proof issuance MUST fail.
	// 人工补签 HTTP 契约：缺失 is_late 必须返回 400（禁止隐式降级为 false），签发证明后篡改 is_late 必须失败。
	cpID := detail.Checkpoints[0].ID
	missingLateOpt := doReq(http.MethodPost, "/api/v1/activities/step-up/options", adminTok, cfg.PublicOrigin, map[string]any{
		"purpose": "activity_attendance_override",
		"method":  "email_otp",
		"target": map[string]any{
			"activity_id":   detail.ID,
			"checkpoint_id": cpID,
			"action":        "manual",
			"user_id":       memberID,
			"reason":        "Verified at entrance",
		},
	}, nil)
	if missingLateOpt.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when step-up options omits is_late, got %d %s", missingLateOpt.Code, missingLateOpt.Body.String())
	}
	lateFalseOpt := doReq(http.MethodPost, "/api/v1/activities/step-up/options", adminTok, cfg.PublicOrigin, map[string]any{
		"purpose": "activity_attendance_override",
		"method":  "email_otp",
		"target": map[string]any{
			"activity_id":   detail.ID,
			"checkpoint_id": cpID,
			"action":        "manual",
			"user_id":       memberID,
			"is_late":       false,
			"reason":        "Verified at entrance",
		},
	}, nil)
	if lateFalseOpt.Code != http.StatusOK {
		t.Fatalf("expected 200 for explicit is_late=false step-up options, got %d %s", lateFalseOpt.Code, lateFalseOpt.Body.String())
	}
	var proofFalse struct {
		StepUpID string `json:"step_up_id"`
	}
	_ = json.Unmarshal(lateFalseOpt.Body.Bytes(), &proofFalse)
	missingLateExec := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/attendance/manual", adminTok, cfg.PublicOrigin, map[string]any{
		"checkpoint_id": cpID,
		"user_id":       memberID,
		"reason":        "Verified at entrance",
		"step_up_id":    proofFalse.StepUpID,
	}, nil)
	if missingLateExec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when manual attendance omits is_late, got %d %s", missingLateExec.Code, missingLateExec.Body.String())
	}
	tamperedLateExec := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/attendance/manual", adminTok, cfg.PublicOrigin, map[string]any{
		"checkpoint_id": cpID,
		"user_id":       memberID,
		"is_late":       true,
		"reason":        "Verified at entrance",
		"step_up_id":    proofFalse.StepUpID,
	}, nil)
	if tamperedLateExec.Code != http.StatusBadRequest || !strings.Contains(tamperedLateExec.Body.String(), `"invalid_or_expired_step_up"`) {
		t.Fatalf("expected 400 invalid_or_expired_step_up when manual attendance tampers is_late false->true, got %d %s", tamperedLateExec.Code, tamperedLateExec.Body.String())
	}
	lateTrueOpt := doReq(http.MethodPost, "/api/v1/activities/step-up/options", adminTok, cfg.PublicOrigin, map[string]any{
		"purpose": "activity_attendance_override",
		"method":  "email_otp",
		"target": map[string]any{
			"activity_id":   detail.ID,
			"checkpoint_id": cpID,
			"action":        "manual",
			"user_id":       memberID,
			"is_late":       true,
			"reason":        "Arrived after start",
		},
	}, nil)
	if lateTrueOpt.Code != http.StatusOK {
		t.Fatalf("expected 200 for explicit is_late=true step-up options, got %d %s", lateTrueOpt.Code, lateTrueOpt.Body.String())
	}
	var proofTrue struct {
		StepUpID string `json:"step_up_id"`
	}
	_ = json.Unmarshal(lateTrueOpt.Body.Bytes(), &proofTrue)
	validLateExec := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/attendance/manual", adminTok, cfg.PublicOrigin, map[string]any{
		"checkpoint_id": cpID,
		"user_id":       memberID,
		"is_late":       true,
		"reason":        "Arrived after start",
		"step_up_id":    proofTrue.StepUpID,
	}, nil)
	if validLateExec.Code != http.StatusCreated || !strings.Contains(validLateExec.Body.String(), `"is_late":true`) {
		t.Fatalf("expected 201 with is_late:true for matching bound proof, got %d %s", validLateExec.Code, validLateExec.Body.String())
	}
	replayExec := doReq(http.MethodPost, "/api/v1/admin/activities/"+detail.ID+"/attendance/manual", adminTok, cfg.PublicOrigin, map[string]any{
		"checkpoint_id": cpID,
		"user_id":       memberID,
		"is_late":       true,
		"reason":        "Arrived after start",
		"step_up_id":    proofTrue.StepUpID,
	}, nil)
	if replayExec.Code != http.StatusBadRequest || !strings.Contains(replayExec.Body.String(), `"invalid_or_expired_step_up"`) {
		t.Fatalf("expected 400 invalid_or_expired_step_up on proof replay, got %d %s", replayExec.Code, replayExec.Body.String())
	}
}
