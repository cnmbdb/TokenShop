import tailwindcss from "@tailwindcss/vite";
export default {
  esbuild: { jsx: "automatic" },
  plugins: [tailwindcss()],
  server: { host: "0.0.0.0", proxy: { "/api": { target: "http://127.0.0.1:8080", changeOrigin: false } } },
};
