import { randomUUID } from "node:crypto";
import { type APIRequestContext, type BrowserContext, expect, type Page } from "@playwright/test";
import {
  account,
  dbExec,
  dbScalar,
  installVirtualAuthenticator,
  openQa,
  otpLogin,
  registerPasskey,
  resetPasskeyState,
} from "./support";

export async function startAdmin(
  page: Page,
  context: BrowserContext,
  request: APIRequestContext,
  role: "membership_admin" | "access_admin" | "activity_admin",
) {
  resetPasskeyState();
  await installVirtualAuthenticator(context);
  await openQa(page);
  await otpLogin(page, request, account("alternate"), true);
  await registerPasskey(page);
  const actor = dbScalar(`SELECT id FROM users WHERE login_name='${account("alternate").login}'`);
  expect(actor).toMatch(/^[0-9a-f-]{36}$/);
  const target = randomUUID();
  const login = `admin-test-${target.slice(0, 8)}`;
  const assignment = randomUUID();
  // Seed only this suite's memberships and grants. Never truncate shared history between tests.
  // 只准备本专项的成员和操作权限；不在用例间清空历史。
  dbExec(`BEGIN; INSERT INTO users(id,email,login_name,display_name) VALUES('${target}','${login}@example.invalid','${login}','${login}');
    INSERT INTO memberships(user_id,status,joined_at) VALUES('${actor}','active',now()) ON CONFLICT(user_id) DO NOTHING;
    ${role === "access_admin" ? `INSERT INTO memberships(user_id,status,joined_at) VALUES('${target}','active',now());` : ""}
    INSERT INTO role_assignments(id,user_id,role_id,scope,grant_source,grant_operator,grant_reason) VALUES('${assignment}','${actor}','${role}','global','cli','d4 browser','isolated UI test'); COMMIT;`);
  function finish() {
    dbExec(
      `UPDATE role_assignments SET revoked_at=clock_timestamp(),revoke_source='cli',revoke_operator='d4 browser',revoke_reason='test complete' WHERE id='${assignment}' AND revoked_at IS NULL`,
    );
  }
  return { actor, target, login, finish };
}
