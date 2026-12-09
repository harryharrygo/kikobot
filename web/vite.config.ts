import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';

const apiTarget = process.env.KIKOBOT_API_ORIGIN || 'http://127.0.0.1:19090';

export default defineConfig({
  plugins: [vue()],
  server: {
    host: '127.0.0.1',
    port: 15175,
    proxy: {
      '/api': {
        target: apiTarget,
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
});
