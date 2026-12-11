import { mutationHeaders } from './csrf';
import { requestJson } from './request';

export async function sendSMTPTest(confirmedEmail: string): Promise<void> {
  await requestJson('/api/v1/admin/smtp/test', {
    method: 'POST',
    headers: mutationHeaders(),
    body: JSON.stringify({ confirm_email: confirmedEmail }),
    errorLabel: 'SMTP test',
  });
}
