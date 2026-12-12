// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';
import { IconUploadValidationError, readIconUpload } from '../src/lib/icon-upload';

describe('icon validation and encoding shared by instance and repository settings', () => {
  it.each([
    ['png', [137, 80, 78, 71, 13, 10, 26, 10], 'iVBORw0KGgo='],
    ['jpeg', [255, 216, 255], '/9j/'],
  ] as const)('uses the %s signature instead of the extension or MIME claim', async (type, signature, encoded) => {
    const file = new File([new Uint8Array(signature)], 'test.svg', { type: 'image/svg+xml' });
    await expect(readIconUpload(file)).resolves.toBe(`data:image/${type};base64,${encoded}`);
  });

  it.each([0, 64 * 1024 + 1])('rejects size %i before attempting a read', async (size) => {
    const file = new File([new Uint8Array(size)], 'test.png');
    const read = vi.spyOn(file, 'arrayBuffer');
    await expect(readIconUpload(file)).rejects.toThrow('no larger than 64 KiB');
    expect(read).not.toHaveBeenCalled();
  });

  it('rejects other formats even when they claim a valid MIME type', async () => {
    const file = new File(['<svg/>'], 'test.png', { type: 'image/png' });
    await expect(readIconUpload(file)).rejects.toThrow(IconUploadValidationError);
  });
});
