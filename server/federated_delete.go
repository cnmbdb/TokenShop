package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const nativeDeleteScope = "admin.user.delete"

type nativeDeleteRequirements struct {
	Scope   string `json:"scope"`
	Methods []struct {
		Method    string `json:"method"`
		Available bool   `json:"available"`
	} `json:"methods"`
	PasswordEncryptionEnabled bool `json:"password_encryption_enabled"`
}

// The proof must belong to the same New API root as the integration token.
// Never ask an unrelated administrator for the integration account's password.
func authorizedNativeDelete(tx *sql.Tx, u User) (int64, bool) {
	if !federatedMode() || u.RoleID != root {
		return 0, false
	}
	id, err := strconv.ParseInt(os.Getenv("NEW_API_USER_ID"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	var linked bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM newapi_links l JOIN newapi_directory d ON d.id=l.newapi_id WHERE l.user_id=$1 AND l.issuer=$2 AND l.newapi_id=$3 AND d.seen AND d.status=1 AND d.upstream_role=100)`, u.ID, federationIssuer(), id).Scan(&linked)
	return id, err == nil && linked
}
func readNativeDeleteRequirements(ctx context.Context) (nativeDeleteRequirements, error) {
	var req nativeDeleteRequirements
	err := newAPIRequest(ctx, "GET", "verify/methods?scope="+nativeDeleteScope, nil, &req)
	if err == nil && req.Scope != nativeDeleteScope {
		err = unavailable
	}
	return req, err
}
func (a *app) nativeDeleteMethods(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	if _, ok := authorizedNativeDelete(tx, u); !ok {
		fail(w, 403, "请使用集成令牌所属的 New API 超级管理员登录")
		return
	}
	req, err := readNativeDeleteRequirements(r.Context())
	if err != nil {
		fail(w, 503, "无法读取原生删除验证方式，请检查 New API 用户编辑权限")
		return
	}
	methods := []string{}
	for _, m := range req.Methods {
		if m.Available && (m.Method == "password" || m.Method == "2fa") {
			methods = append(methods, m.Method)
		}
	}
	respond(w, struct{ Methods []string }{methods})
}

// Honor New API's optional password encryption rather than disabling it. The
// short-lived password is never stored, logged, or returned by TokenShop.
func encryptedNativePassword(ctx context.Context, password string) (string, string, error) {
	var key struct {
		Enabled   bool   `json:"enabled"`
		KID       string `json:"kid"`
		PublicKey string `json:"public_key"`
	}
	if err := newAPIRequest(ctx, "GET", "user/login/encryption-key", nil, &key); err != nil || !key.Enabled || key.KID == "" {
		return "", "", unavailable
	}
	block, _ := pem.Decode([]byte(key.PublicKey))
	if block == nil {
		return "", "", unavailable
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", "", unavailable
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok || rsaPub.N.BitLen() < 2048 {
		return "", "", unavailable
	}
	secret := make([]byte, 32)
	nonce := make([]byte, 12)
	if _, err = rand.Read(secret); err != nil {
		return "", "", unavailable
	}
	if _, err = rand.Read(nonce); err != nil {
		return "", "", unavailable
	}
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, rsaPub, secret, []byte("password-v2"))
	if err != nil {
		return "", "", unavailable
	}
	enc, err := aes.NewCipher(secret)
	if err != nil {
		return "", "", unavailable
	}
	gcm, err := cipher.NewGCM(enc)
	if err != nil {
		return "", "", unavailable
	}
	b64 := base64.StdEncoding.EncodeToString
	return "v2." + b64(wrapped) + "." + b64(nonce) + "." + b64(gcm.Seal(nil, nonce, []byte(password), []byte("password-v2:"+key.KID))), key.KID, nil
}
func (a *app) deleteNativeMember(w http.ResponseWriter, r *http.Request, tx *sql.Tx, u User) {
	operator, ok := authorizedNativeDelete(tx, u)
	if !ok {
		fail(w, 403, "仅集成令牌所属的 New API 超级管理员可删除普通会员")
		return
	}
	var in struct {
		NewAPIID                                  int64
		Username, Confirm, Method, Password, Code string
	}
	if !decode(w, r, &in) {
		return
	}
	if in.NewAPIID <= 0 || in.NewAPIID == operator || in.Username == "" || in.Confirm != in.Username {
		fail(w, 400, "请输入要删除账号的完整用户名确认")
		return
	}
	if in.Method != "password" && in.Method != "2fa" {
		fail(w, 400, "请选择原生安全验证方式")
		return
	}
	if len(in.Password) > 512 || len(in.Code) > 64 || in.Method == "password" && in.Password == "" || in.Method == "2fa" && in.Code == "" {
		fail(w, 400, "请输入有效的安全验证信息")
		return
	}
	if !a.allow(w, fmt.Sprintf("native-delete:%d", u.ID), 8) {
		return
	}
	if _, err := tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(771823,1)"); err != nil {
		internal(w, err)
		return
	}
	var up directoryUser
	if err := newAPIRequest(r.Context(), "GET", fmt.Sprintf("user/%d", in.NewAPIID), nil, &up); err != nil || up.ID != in.NewAPIID || up.Role != 1 || up.Username != in.Username || up.DeletedAt != nil || up.DeletedAtSnake != nil {
		fail(w, 409, "只能删除已核实的普通会员，请刷新目录")
		return
	}
	var local sql.NullInt64
	var localRole sql.NullInt64
	err := tx.QueryRow(`SELECT u.id,u.role_id FROM newapi_links l JOIN users u ON u.id=l.user_id WHERE l.issuer=$1 AND l.newapi_id=$2`, federationIssuer(), up.ID).Scan(&local, &localRole)
	if err != nil && err != sql.ErrNoRows {
		internal(w, err)
		return
	}
	if local.Valid {
		if local.Int64 == u.ID || localRole.Int64 != member {
			fail(w, 403, "不能删除当前账号或管理员")
			return
		}
		// Do not erase or abandon an operating supplier's consignment. An admin
		// must first take down the listing and wait for any dispatch to finish.
		var busy bool
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM supplier_resources r LEFT JOIN sale_listings s ON s.resource_id=r.id WHERE r.owner_id=$1 AND (r.status IN ('pending','checking','active') OR r.channel_status=1 OR COALESCE(s.enabled,false) OR COALESCE(s.phase,'') IN ('queued','provisioning','review') OR EXISTS(SELECT 1 FROM dispatches d WHERE d.resource_id=r.id AND d.released IS NULL AND d.expires>now())))`, local.Int64).Scan(&busy)
		if err != nil {
			internal(w, err)
			return
		}
		if busy {
			fail(w, 409, "该会员仍有托售账号运行、待核查或未完成请求，请先下架并暂停托售")
			return
		}
	}
	req, err := readNativeDeleteRequirements(r.Context())
	if err != nil {
		fail(w, 503, "无法读取原生删除验证方式")
		return
	}
	allowed := false
	for _, m := range req.Methods {
		if m.Method == in.Method && m.Available {
			allowed = true
		}
	}
	if !allowed {
		fail(w, 403, "当前验证方式不可用，请使用 New API 原生页面完成验证")
		return
	}
	payload := map[string]any{"scope": nativeDeleteScope, "method": in.Method, "context": map[string]any{"user_id": up.ID}}
	if in.Method == "password" {
		if req.PasswordEncryptionEnabled {
			encrypted, kid, e := encryptedNativePassword(r.Context(), in.Password)
			if e != nil {
				fail(w, 503, "无法取得原生密码加密密钥")
				return
			}
			payload["password_encrypted"] = encrypted
			payload["encryption_key_id"] = kid
		} else {
			payload["password"] = in.Password
		}
	} else {
		payload["code"] = in.Code
	}
	var proof struct {
		ProofToken string `json:"proof_token"`
		Scope      string `json:"scope"`
		Method     string `json:"method"`
		ExpiresAt  int64  `json:"expires_at"`
	}
	err = newAPIRequest(r.Context(), "POST", "verify", payload, &proof)
	if err != nil || proof.ProofToken == "" || proof.Scope != nativeDeleteScope || proof.Method != in.Method || proof.ExpiresAt <= time.Now().Unix() {
		fail(w, 403, "原生安全验证未通过，请核实管理员验证信息")
		return
	}
	// Native manage/delete is the soft-delete route. Never call hard DELETE.
	// Re-read the target after step-up to catch concurrent role/name changes.
	var target directoryUser
	if err = newAPIRequest(r.Context(), "GET", fmt.Sprintf("user/%d", up.ID), nil, &target); err != nil || target.ID != up.ID || target.Role != 1 || target.Username != up.Username {
		fail(w, 409, "目标身份已变化，请刷新重试")
		return
	}
	if err = newAPIRequestWithProof(r.Context(), "POST", "user/manage", map[string]any{"id": up.ID, "action": "delete"}, nil, proof.ProofToken); err != nil {
		fail(w, 502, "删除结果未确认，请先同步目录核实，不要重复提交")
		return
	}
	deleted, err := findNativeUsername(r.Context(), up.Username)
	if err != nil || deleted == nil || deleted.ID != up.ID || (deleted.DeletedAt == nil && deleted.DeletedAtSnake == nil) {
		fail(w, 502, "原生删除已提交，归档核验未完成，请立即同步目录")
		return
	}
	if _, err = tx.Exec(`INSERT INTO newapi_directory(id,username,email,status,seen,upstream_role) VALUES($1,$2,$3,2,false,1) ON CONFLICT(id) DO UPDATE SET seen=false,status=2,updated_at=now()`, up.ID, up.Username, up.Email); err != nil {
		internal(w, err)
		return
	}
	if local.Valid {
		if _, err = tx.Exec("UPDATE users SET enabled=false WHERE id=$1 AND role_id=1", local.Int64); err != nil {
			internal(w, err)
			return
		}
		if _, err = tx.Exec("DELETE FROM sessions WHERE user_id=$1", local.Int64); err != nil {
			internal(w, err)
			return
		}
	}
	done(w, tx, audit(tx, u.ID, "删除统一登录普通会员", fmt.Sprintf("New API #%d · %s", up.ID, strings.TrimSpace(up.Username))))
}
