import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import tseslint from 'typescript-eslint'
import { defineConfig, globalIgnores } from 'eslint/config'

export default defineConfig([
  globalIgnores(['dist']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommended,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
    ],
    languageOptions: {
      globals: globals.browser,
    },
    rules: {
      // 挂载时数据获取 / 主题与路由同步等都属于合法的 effect 内 setState 场景，
      // 该规则在这些模式下误报较多，降级为告警以免阻塞构建。
      'react-hooks/set-state-in-effect': 'warn',
      // Context 文件同时导出 Provider 与配套 hook 是常见模式，
      // 该规则仅影响热更新（HMR），降级为告警。
      'react-refresh/only-export-components': 'warn',
    },
  },
])
