// Keep previews in step with the audit service's rejection of accidentally pasted credentials.
// 核对变更时沿用审计服务的规则，拦截误粘贴的凭据。
const sensitive =
  /[a-z0-9_-]{43}|[0-9]{6}|(?:cookie|authorization)\s*:|(?:xca_session(?:_dev)?|step_up_id|token|otp|password)\s*[:=]/i;

export function validAdminReason(input: string): boolean {
  const reason = input.trim();
  return /^[^\p{Cc}\p{Cs}@]{1,240}$/u.test(reason) && !sensitive.test(reason);
}
