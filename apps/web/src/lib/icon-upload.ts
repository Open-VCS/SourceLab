export class IconUploadValidationError extends Error {}

// Local format check improves feedback; the server still validates both the
// actual MIME type and decoded dimensions before storing the image.
export async function readIconUpload(file: File): Promise<string> {
  if (file.size < 1 || file.size > 64 * 1024) {
    throw new IconUploadValidationError('Choose a PNG or JPEG no larger than 64 KiB.');
  }
  const bytes = new Uint8Array(await file.arrayBuffer());
  const png = [137, 80, 78, 71, 13, 10, 26, 10].every((byte, index) => byte === bytes[index]);
  const jpeg = bytes[0] === 255 && bytes[1] === 216 && bytes[2] === 255;
  if (!png && !jpeg) throw new IconUploadValidationError('Choose a PNG or JPEG. SVG and other formats are not supported.');
  const encoded = btoa(Array.from(bytes, (byte) => String.fromCharCode(byte)).join(''));
  return `data:image/${png ? 'png' : 'jpeg'};base64,${encoded}`;
}
