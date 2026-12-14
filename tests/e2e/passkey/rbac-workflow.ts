import { getAuthClient } from "../../../app/features/auth/session/client";
import {
  type AssignmentRequest,
  RoleAssignmentWorkflow,
} from "../../../app/features/authorization/assignments";

// The isolated browser imports this entry instead of exposing a role-management page.
// 隔离浏览器导入此入口，不新增角色管理页面。
export async function change(request: AssignmentRequest, method: "passkey" | "email_otp") {
  const auth = getAuthClient();
  const stop = auth.start();
  try {
    const session = await auth.getSession();
    if (!session.ok || !session.value) throw new Error("Expected a verified fixture session");
    return await new RoleAssignmentWorkflow(auth).prepare(request).submit(method);
  } finally {
    stop();
  }
}
