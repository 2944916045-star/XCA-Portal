package migrations

const (
	oidcStateRule = `octet_length(state) <= 512 AND state COLLATE "C" !~ '[^ -~]'`
	oidcNonceRule = `octet_length(nonce) <= 512 AND nonce COLLATE "C" !~ '[\u0001-\u001F\u007F-\u009F]'`
)

// The column signatures use catalog type names, '?' for nullable and '=' for a database default.
// 列签名使用系统目录类型名，问号表示可空，等号表示数据库提供默认值。
const oidcStructureFingerprint = `WITH objects AS (
	SELECT c.* FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = $1
), functions AS (
	SELECT p.* FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
	WHERE n.nspname = $1 AND p.proname IN ('oidc_provider_change','oidc_audit_change','oidc_revoke','oidc_valid_scopes','oidc_valid_uris')
), tables_expected(table_name, signature) AS (VALUES
	('oidc_provider', 'singleton:bool= state:text'),
	('oidc_clients', 'id:text name:text description:text= redirect_uris:_text post_logout_uris:_text= backchannel_uri:text= scopes:_text preauthorized:bool= enabled:bool= secret_digest:bytea? secret_version:int4= rotated_at:timestamptz= created_at:timestamptz='),
	('oidc_keys', 'kid:text issuer:text public_key:bytea private_key:bytea? created_at:timestamptz= retired_at:timestamptz? revoked_at:timestamptz?'),
	('oidc_requests', 'digest:bytea browser_digest:bytea client_id:text redirect_uri:text state:text nonce:text challenge:text scopes:_text user_id:uuid? session_id:uuid? reauth:bool= max_age:int4? created_at:timestamptz= expires_at:timestamptz= reauthenticated_at:timestamptz? reauth_method:text?'),
	('oidc_grants', 'user_id:uuid client_id:text scopes:_text granted_at:timestamptz= revoked_at:timestamptz?'),
	('oidc_sessions', 'sid:uuid= session_id:uuid user_id:uuid client_id:text created_at:timestamptz= revoked_at:timestamptz?'),
	('oidc_codes', 'digest:bytea sid:uuid redirect_uri:text challenge:text nonce:text scopes:_text expires_at:timestamptz= used_at:timestamptz? reauthenticated_at:timestamptz? reauth_method:text?'),
	('oidc_tokens', 'digest:bytea code_digest:bytea expires_at:timestamptz= revoked_at:timestamptz?'),
	('oidc_logouts', 'digest:bytea browser_digest:bytea client_id:text session_id:uuid? sid:uuid? redirect_uri:text state:text expires_at:timestamptz= hint_kid:text?'),
	('oidc_outbox', 'id:uuid= sid:uuid client_id:text uri:text created_at:timestamptz= next_attempt_at:timestamptz= attempts:int4= delivered_at:timestamptz? failed_at:timestamptz?'),
	('oidc_audit', 'id:uuid= occurred_at:timestamptz= correlation_id:uuid operation:text actor_source:text actor_id:uuid? operator:text? reason:text? target_user_id:uuid? client_id:text? kid:text? sid:uuid? secret_version:int4? scopes:_text? attempts:int4? before_state:text? after_state:text')
), signatures AS (
	SELECT o.relname, string_agg(concat(a.attname, ':', t.typname, CASE WHEN NOT a.attnotnull THEN '?' END,
		CASE WHEN a.atthasdef THEN '=' END), ' ' ORDER BY a.attnum) AS signature
	FROM objects o JOIN tables_expected e ON o.relname = e.table_name
	JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid JOIN pg_catalog.pg_type t ON t.oid = a.atttypid
	WHERE o.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped AND t.typnamespace = 'pg_catalog'::regnamespace
	GROUP BY o.relname
), indexes AS (
	SELECT o.relname, idx.relname AS index_name, i.indisprimary, i.indisunique, i.indpred IS NOT NULL AS partial,
		pg_catalog.pg_get_expr(i.indpred, i.indrelid) AS predicate,
		ARRAY(SELECT a.attname::text FROM unnest(i.indkey) WITH ORDINALITY col(num, pos)
			JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid AND a.attnum = col.num ORDER BY col.pos) AS columns
	FROM objects o JOIN pg_catalog.pg_index i ON i.indrelid = o.oid JOIN objects idx ON idx.oid = i.indexrelid
	WHERE i.indisvalid AND (o.relname IN (SELECT table_name FROM tables_expected) OR idx.relname = 'sessions_oidc_owner')
), checks AS (
	SELECT o.relname, k.conname, pg_catalog.pg_get_constraintdef(k.oid) AS definition
	FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid WHERE k.contype = 'c' AND k.convalidated
), correlations(table_name, field) AS (VALUES
	('oidc_requests','state'), ('oidc_requests','nonce'), ('oidc_codes','nonce'), ('oidc_logouts','state')
), hooks_expected(table_name, trigger_name, kind, recorder) AS (VALUES
	('oidc_clients','oidc_audit_client',29,'oidc_audit_change'), ('oidc_keys','oidc_audit_key',29,'oidc_audit_change'),
	('oidc_grants','oidc_audit_grant',29,'oidc_audit_change'), ('oidc_sessions','oidc_audit_session',29,'oidc_audit_change'),
	('oidc_outbox','oidc_audit_logout',29,'oidc_audit_change'), ('oidc_clients','oidc_revoke_client',17,'oidc_revoke'),
	('oidc_grants','oidc_revoke_grant',17,'oidc_revoke'), ('sessions','oidc_revoke_session',17,'oidc_revoke'),
	('users','oidc_revoke_account',17,'oidc_revoke')
	,('oidc_provider','oidc_provider_transition',17,'oidc_provider_change')
)
SELECT CASE WHEN NOT $2 THEN
	NOT EXISTS (SELECT FROM objects WHERE relname IN (SELECT table_name FROM tables_expected) OR relname = 'sessions_oidc_owner')
	AND NOT EXISTS (SELECT FROM functions)
	AND NOT EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE (o.relname,t.tgname) IN (SELECT table_name,trigger_name FROM hooks_expected))
ELSE
	NOT EXISTS (SELECT FROM tables_expected e WHERE NOT EXISTS (
		SELECT FROM signatures s WHERE s.relname = e.table_name AND s.signature = e.signature))
	AND NOT EXISTS (SELECT FROM correlations e JOIN objects o ON o.relname = e.table_name
		JOIN pg_catalog.pg_attribute a ON a.attrelid = o.oid AND a.attname = e.field AND NOT a.attisdropped
		LEFT JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid AND k.contype = 'c' AND a.attnum = ANY(k.conkey)
		WHERE NOT k.convalidated OR k.conname <> concat(e.table_name, '_', e.field, '_check')
			OR translate(replace(pg_catalog.pg_get_expr(k.conbin, k.conrelid), '::text', ''), '()', '')
				IS DISTINCT FROM translate(CASE
					WHEN $3 AND e.field = 'state' THEN $rule$` + oidcStateRule + `$rule$
					WHEN $3 THEN $rule$` + oidcNonceRule + `$rule$
					WHEN e.table_name <> 'oidc_logouts' THEN format($rule$%s <> ''$rule$, e.field)
				END, '()', ''))
	AND (EXISTS (SELECT FROM checks WHERE relname='email_challenges' AND conname='email_challenges_purpose'
		AND strpos(definition,'reauth_request') > 0 AND strpos(definition,'invitation_id IS NULL') > 0))
	AND (EXISTS (SELECT FROM checks WHERE relname='passkey_step_up' AND conname='passkey_step_up_intent'
		AND strpos(definition,'''oidc_reauth''') > 0))
	AND (SELECT count(*) FROM checks WHERE conname IN ('oidc_requests_proof','oidc_codes_proof')
		AND strpos(definition,'reauthenticated_at IS NULL') > 0) = 2
	AND EXISTS (SELECT FROM checks WHERE relname='oidc_provider' AND strpos(definition,'draining') > 0
		AND strpos(definition,'retired') > 0 AND strpos(definition,'paused') > 0)
	AND EXISTS (SELECT FROM checks WHERE relname='oidc_audit' AND conname='oidc_audit_operation'
		AND strpos(definition, 'provider.finalized_with_failures') > 0)
	AND (SELECT count(*) = 11 FROM indexes WHERE indisprimary AND (relname, columns) IN (
		('oidc_provider',ARRAY['singleton']),
		('oidc_clients',ARRAY['id']), ('oidc_keys',ARRAY['kid']), ('oidc_grants',ARRAY['user_id','client_id']),
		('oidc_requests',ARRAY['digest']), ('oidc_sessions',ARRAY['sid']), ('oidc_codes',ARRAY['digest']),
		('oidc_tokens',ARRAY['digest']), ('oidc_logouts',ARRAY['digest']), ('oidc_outbox',ARRAY['id']), ('oidc_audit',ARRAY['id'])))
	AND (SELECT count(*) = 3 FROM indexes WHERE indisunique AND NOT indisprimary AND NOT partial AND (relname, columns) IN (
		('sessions',ARRAY['id','user_id']), ('oidc_tokens',ARRAY['code_digest']), ('oidc_outbox',ARRAY['sid'])))
	AND EXISTS (SELECT FROM indexes WHERE relname = 'oidc_keys' AND index_name = 'oidc_keys_active' AND indisunique
		AND strpos(predicate, 'retired_at IS NULL') > 0 AND strpos(predicate, 'revoked_at IS NULL') > 0)
	AND EXISTS (SELECT FROM indexes WHERE relname = 'oidc_sessions' AND index_name = 'oidc_sessions_active' AND indisunique
		AND columns = ARRAY['session_id','client_id'] AND strpos(predicate, 'revoked_at IS NULL') > 0)
	AND (SELECT count(*) = 4 FROM indexes WHERE columns = ARRAY['expires_at'] AND NOT partial AND index_name IN (
		'oidc_requests_expiry','oidc_logouts_expiry','oidc_codes_expiry','oidc_tokens_expiry'))
	AND EXISTS (SELECT FROM indexes WHERE relname = 'oidc_outbox' AND index_name = 'oidc_outbox_ready'
		AND columns = ARRAY['next_attempt_at','id'] AND partial)
	AND (SELECT count(*) = 9 FROM objects o JOIN pg_catalog.pg_constraint k ON k.conrelid = o.oid
		JOIN objects parent ON parent.oid = k.confrelid WHERE k.contype = 'f' AND k.convalidated AND k.confupdtype = 'a'
		AND (o.relname, parent.relname, k.confdeltype, k.confmatchtype) IN (
			('oidc_requests','oidc_clients','a','s'), ('oidc_requests','sessions','c','f'),
			('oidc_grants','oidc_clients','a','s'), ('oidc_grants','users','a','s'),
			('oidc_sessions','oidc_grants','a','s'), ('oidc_sessions','sessions','c','s'),
			('oidc_codes','oidc_sessions','c','s'), ('oidc_tokens','oidc_codes','c','s'), ('oidc_logouts','oidc_clients','a','s')))
	AND (SELECT count(*) = 4 FROM checks WHERE relname IN ('oidc_clients','oidc_requests','oidc_grants','oidc_codes')
		AND strpos(definition,'oidc_valid_scopes(scopes)') > 0)
	AND (SELECT count(*) = 7 FROM checks WHERE relname IN ('oidc_clients','oidc_requests','oidc_codes','oidc_tokens','oidc_logouts')
		AND strpos(definition,'octet_length(') > 0 AND strpos(definition,'digest) = 32') > 0)
	AND EXISTS (SELECT FROM checks WHERE relname = 'oidc_clients' AND conname = 'oidc_clients_preauthorization'
		AND strpos(definition, 'preauthorized') > 0 AND strpos(definition, '''email''') > 0)
	AND EXISTS (SELECT FROM checks WHERE relname = 'oidc_keys' AND conname = 'oidc_keys_signer'
		AND strpos(definition, 'private_key IS NOT NULL') > 0 AND strpos(definition, 'revoked_at IS NULL') > 0)
	AND EXISTS (SELECT FROM checks WHERE relname = 'oidc_audit' AND conname = 'oidc_audit_safe_text'
		AND NOT EXISTS (SELECT FROM unnest(ARRAY['operator','reason','!~*','@','{43}','{6}','cookie','authorization',
			'password','step_up_id','secret','code_verifier']) token WHERE strpos(definition, token) = 0))
	AND (SELECT count(*) = 3 FROM checks WHERE relname = 'oidc_audit' AND (
		(conname = 'oidc_audit_actor' AND strpos(definition,'actor_source') > 0 AND strpos(definition,'reason') > 0) OR
		(conname = 'oidc_audit_target' AND strpos(definition,'target_user_id') > 0 AND strpos(definition,'kid') > 0) OR
		(conname = 'oidc_audit_operation' AND NOT EXISTS (SELECT FROM unnest(ARRAY['client.created','client.disabled',
			'client.secret_rotated','client.secret_revoked','key.activated','key.retired','key.revoked','grant.granted',
			'grant.revoked','session.created','session.revoked','logout.queued','logout.retried','logout.delivered','logout.failed'])
			token WHERE strpos(definition, token) = 0))))
	AND EXISTS (SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid
		WHERE o.relname = 'oidc_audit' AND o.relrowsecurity AND NOT o.relforcerowsecurity
		AND NOT EXISTS (SELECT FROM pg_catalog.pg_policy p WHERE p.polrelid = o.oid)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(o.relacl) a WHERE a.grantee <> o.relowner)
		AND NOT EXISTS (SELECT FROM pg_catalog.pg_attribute col, LATERAL pg_catalog.aclexplode(col.attacl) a
			WHERE col.attrelid = o.oid AND a.grantee <> o.relowner)
		AND t.tgname = 'oidc_audit_immutable' AND t.tgtype = 58 AND NOT t.tgisinternal AND t.tgenabled IN ('O','A')
		AND t.tgfoid = pg_catalog.to_regprocedure(format('%I.audit_reject_change()', $1)))
	AND NOT EXISTS (SELECT FROM hooks_expected e WHERE NOT EXISTS (
		SELECT FROM objects o JOIN pg_catalog.pg_trigger t ON t.tgrelid = o.oid JOIN functions f ON f.oid = t.tgfoid
		WHERE o.relname = e.table_name AND t.tgname = e.trigger_name AND t.tgtype = e.kind AND f.proname = e.recorder
		AND NOT t.tgisinternal AND t.tgenabled IN ('O','A') AND (t.tgqual IS NOT NULL) = (e.recorder = 'oidc_revoke')
		AND f.prosecdef AND f.proowner = (SELECT relowner FROM objects WHERE relname = 'oidc_audit')
		AND format('search_path=%I, pg_temp', $1) = ANY(f.proconfig)
		AND NOT EXISTS (SELECT FROM pg_catalog.aclexplode(coalesce(f.proacl, pg_catalog.acldefault('f',f.proowner))) a
			WHERE a.grantee <> f.proowner AND a.privilege_type = 'EXECUTE')))
END`
