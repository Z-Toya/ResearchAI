export type StageFileKind = 'image' | 'sheet' | 'pdf' | 'doc';

export const KIND_LABEL: Record<StageFileKind, string> = {
  image: '图片',
  sheet: '数据表',
  pdf: 'PDF',
  doc: 'Word',
};

const IMAGE_TYPES: Record<string, string> = {
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.webp': 'image/webp',
  '.gif': 'image/gif',
  '.bmp': 'image/bmp',
  '.svg': 'image/svg+xml',
};

export function fileExt(name: string): string {
  const dot = name.lastIndexOf('.');
  return dot >= 0 ? name.slice(dot).toLowerCase() : '';
}

export function stageFileKind(fileName: string): StageFileKind {
  const ext = fileExt(fileName);
  if (ext in IMAGE_TYPES) return 'image';
  if (ext === '.pdf') return 'pdf';
  if (ext === '.xls' || ext === '.xlsx' || ext === '.csv') return 'sheet';
  return 'doc';
}

// exceljs cannot read the legacy binary .xls container; only OOXML and CSV can be charted.
export function canChartSheet(fileName: string): boolean {
  const ext = fileExt(fileName);
  return ext === '.xlsx' || ext === '.csv';
}

// The download endpoint answers with application/octet-stream for most types, so the
// browser needs the real image type before it will decode the bytes in an <img>.
export function toImageBlob(blob: Blob, fileName: string): Blob {
  const type = IMAGE_TYPES[fileExt(fileName)];
  if (!type || blob.type === type) return blob;
  return new Blob([blob], { type });
}
