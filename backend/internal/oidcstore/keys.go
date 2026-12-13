package oidcstore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
)

const rsaBits = 3072

var errSigningKey = errors.New("OIDC signing key unavailable")

func wrappingCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errSigningKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func keyID(public []byte) string {
	hash := sha256.Sum256(public)
	return base64.RawURLEncoding.EncodeToString(hash[:16])
}

func associatedData(issuer, kid string) []byte {
	return []byte(issuer + "\x00" + kid)
}

// Rotation holds only the sealed candidate and the cipher needed to check the old key.
// 轮换对象只保留加密后的候选密钥和检查原密钥所需的密码器。
type Rotation struct {
	issuer string
	kid    string
	public []byte
	sealed []byte
	aead   cipher.AEAD
}

// NewRotation generates the RSA key outside the database transaction and its lock budget.
// 在数据库事务外生成 RSA 密钥，以免占用锁等待时限。
func NewRotation(issuer string, key []byte) (*Rotation, error) {
	if issuer == "" {
		return nil, errSigningKey
	}
	aead, err := wrappingCipher(key)
	if err != nil {
		return nil, err
	}
	private, err := rsa.GenerateKey(rand.Reader, rsaBits)
	if err != nil {
		return nil, err
	}
	public := x509.MarshalPKCS1PublicKey(&private.PublicKey)
	kid := keyID(public)
	der := x509.MarshalPKCS1PrivateKey(private)
	defer clear(der)
	sealed := aead.Seal(nil, nil, der, associatedData(issuer, kid))
	return &Rotation{issuer: issuer, kid: kid, public: public, sealed: sealed, aead: aead}, nil
}

func openKey(aead cipher.AEAD, issuer, kid string, sealed []byte) (*rsa.PrivateKey, error) {
	der, err := aead.Open(nil, nil, sealed, associatedData(issuer, kid))
	if err != nil {
		return nil, errSigningKey
	}
	defer clear(der)
	private, err := x509.ParsePKCS1PrivateKey(der)
	if err != nil || private.N.BitLen() != rsaBits || keyID(x509.MarshalPKCS1PublicKey(&private.PublicKey)) != kid {
		return nil, errSigningKey
	}
	return private, nil
}

const activeKey = `SELECT kid, private_key FROM oidc_keys
	WHERE issuer=$1 AND retired_at IS NULL AND revoked_at IS NULL`

// Apply refuses to replace a healthy signer when the operator supplied a different wrapping key.
// 运维方误用其他加密密钥时拒绝替换当前签名密钥。
func (r *Rotation) Apply(ctx context.Context, tx pgx.Tx) (string, error) {
	var old string
	var sealed []byte
	err := tx.QueryRow(ctx, activeKey+` FOR UPDATE`, r.issuer).Scan(&old, &sealed)
	if err == nil {
		if _, err := openKey(r.aead, r.issuer, old, sealed); err != nil {
			return "", err
		}
		if err := changeOne(ctx, tx, `UPDATE oidc_keys SET retired_at=clock_timestamp(), private_key=NULL
			WHERE kid=$1`, old); err != nil {
			return "", err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	err = changeOne(ctx, tx, `INSERT INTO oidc_keys (kid, issuer, public_key, private_key)
		VALUES ($1,$2,$3,$4)`, r.kid, r.issuer, r.public, r.sealed)
	if err != nil {
		return "", err
	}
	return r.kid, nil
}

// RevokeKey withdraws even a retired public key, without requiring the old decryption key.
// 紧急撤销也可移除已退役的公钥，不依赖旧解密密钥。
func RevokeKey(ctx context.Context, tx pgx.Tx, issuer, kid string) error {
	return changeOne(ctx, tx, `UPDATE oidc_keys SET revoked_at=clock_timestamp(), private_key=NULL
		WHERE issuer=$1 AND kid=$2 AND revoked_at IS NULL`, issuer, kid)
}

// Sign locks the active key through commit so rotation cannot retire it during issuance.
// 签发时锁定当前密钥直至事务提交，防止轮换与签发交错。
func Sign(ctx context.Context, tx pgx.Tx, issuer string, key []byte, typ string, claims any) (string, error) {
	if typ != "JWT" && typ != "logout+jwt" {
		return "", errors.New("unsupported OIDC token type")
	}
	aead, err := wrappingCipher(key)
	if err != nil {
		return "", err
	}
	var kid string
	var sealed []byte
	if err := tx.QueryRow(ctx, activeKey+` FOR SHARE`, issuer).Scan(&kid, &sealed); err != nil {
		return "", err
	}
	private, err := openKey(aead, issuer, kid, sealed)
	if err != nil {
		return "", err
	}
	opts := new(jose.SignerOptions).WithType(jose.ContentType(typ)).WithHeader("kid", kid)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: private}, opts)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

// PublicKeys retains retired verification keys for one day but excludes revoked keys immediately.
// 已退役的验证公钥保留一天，已撤销的公钥立即移除。
func PublicKeys(ctx context.Context, tx pgx.Tx, issuer string) (jose.JSONWebKeySet, error) {
	var set jose.JSONWebKeySet
	rows, err := tx.Query(ctx, `SELECT kid, public_key FROM oidc_keys
		WHERE issuer=$1 AND revoked_at IS NULL AND (retired_at IS NULL OR retired_at > statement_timestamp()-interval '24 hours')
		ORDER BY retired_at DESC NULLS FIRST, kid`, issuer)
	if err != nil {
		return set, err
	}
	defer rows.Close()
	set.Keys = []jose.JSONWebKey{}
	for rows.Next() {
		var kid string
		var der []byte
		if err := rows.Scan(&kid, &der); err != nil {
			return jose.JSONWebKeySet{}, err
		}
		public, err := x509.ParsePKCS1PublicKey(der)
		if err != nil || public.N.BitLen() != rsaBits || kid != keyID(der) {
			return jose.JSONWebKeySet{}, errSigningKey
		}
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: public, KeyID: kid, Algorithm: string(jose.RS256), Use: "sig"})
	}
	return set, rows.Err()
}
