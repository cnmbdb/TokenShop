import tailwindcss from "@tailwindcss/vite";
export default {
  esbuild: { jsx: "automatic" },
  plugins: [tailwindcss()],
  server: { proxy: { "/api": "http://127.0.0.1:8080" } },
};
