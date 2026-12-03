// Mock switch. A public variable injected at build time (only NEXT_PUBLIC_-prefixed vars are readable in the browser).
// Setting NEXT_PUBLIC_MOCK=1 on Vercel runs the whole site on mock, no backend needed.
export const MOCK = process.env.NEXT_PUBLIC_MOCK === "1";
