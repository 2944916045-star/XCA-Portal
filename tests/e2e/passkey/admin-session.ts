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

// Keep a separate custodian so retiring the temporary operator never removes the last global grant.
// 单独保留一位全局管理员，清理临时操作员时不触发最后管理员保护。
const custodian = "b52e084e-f48e-48a2-8d96-01b976e06c58";

type AdminPreset = "full_admin" | "membership_admin" | "activity_admin";

function grants(id: string, role: AdminPreset) {
  const assign = (role: string, source = "cli") =>
    `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
     VALUES('${id}','${role}','global','${source}','d4 browser','isolated UI test') ON CONFLICT DO NOTHING;`;
  return `INSERT INTO memberships(user_id,status,joined_at) VALUES('${id}','active',now()) ON CONFLICT(user_id) DO NOTHING;
    ${role !== "activity_admin" ? assign("membership_admin") : ""}
    ${role !== "membership_admin" ? assign("activity_admin") : ""}
    ${role === "full_admin" ? assign("access_admin", id === custodian ? "cli_bootstrap" : "cli") : ""}`;
}

export function seedGlobal(id: string) {
  dbExec(`BEGIN;
    INSERT INTO users(id,email,login_name,display_name)
      VALUES('${custodian}','browser-guardian@example.invalid','browser-guardian','Browser custodian') ON CONFLICT(id) DO NOTHING;
    ${grants(custodian, "full_admin")}
    ${grants(id, "full_admin")}
    COMMIT;`);
}

export async function startAdmin(
  page: Page,
  context: BrowserContext,
  request: APIRequestContext,
  role: AdminPreset,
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
  if (role === "full_admin") seedGlobal(actor);
  dbExec(`BEGIN; INSERT INTO users(id,email,login_name,display_name) VALUES('${target}','${login}@example.invalid','${login}','${login}');
    ${role === "full_admin" ? `INSERT INTO memberships(user_id,status,joined_at) VALUES('${target}','active',now());` : grants(actor, role)}
    COMMIT;`);
  function finish() {
    dbExec(
      `UPDATE role_assignments SET revoked_at=clock_timestamp(),revoke_source='cli',revoke_operator='d4 browser',revoke_reason='test complete' WHERE user_id='${actor}' AND grant_operator='d4 browser' AND revoked_at IS NULL`,
    );
  }
  return { actor, target, login, finish };
}
