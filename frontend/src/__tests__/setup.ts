import { File } from 'node:buffer';
import '@testing-library/jest-dom/vitest';

// Use the same multipart types as Node fetch. jsdom's File and FormData can
// leave the multipart request body unreadable by MSW on Node 22.
const nativeForm = await new Response('', {
  headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
}).formData();
Object.assign(globalThis, { File, FormData: nativeForm.constructor });

if (typeof globalThis.ResizeObserver === 'undefined') {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}
