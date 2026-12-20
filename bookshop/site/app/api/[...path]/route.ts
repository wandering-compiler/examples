// The API on this app's origin: every /api/* request goes to the gateway at
// W17_API_INTERNAL_URL through the generated client's proxy, which forwards
// the browser's own session and proof and nothing else
// (w17ctl target frontend add wrote this file; it is yours now).
export { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } from '../../../api/server/next';
