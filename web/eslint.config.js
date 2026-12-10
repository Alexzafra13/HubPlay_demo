import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import tseslint from 'typescript-eslint'
import { defineConfig, globalIgnores } from 'eslint/config'

export default defineConfig([
  // e2e/.tmp contiene fixtures generados (¡incluido un MPEG-TS llamado
  // channel.ts que NO es TypeScript!).
  // liquid-glass: copia literal de github.com/bilalgursen/liquid-glass (MIT);
  // no se retoca para poder actualizarla. HubGlass.tsx es nuestro y sí se revisa.
  globalIgnores(['dist', 'e2e/.tmp', 'src/components/liquid-glass/{engine,glass-layer,dom-snapshot,glass-lens,glass-card,glass-popup}.*', 'src/components/liquid-glass/controls/glass/**']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommendedTypeChecked,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
    ],
    languageOptions: {
      ecmaVersion: 2020,
      globals: globals.browser,
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      // Invalidar caché y navegar devuelven promesas que no hace falta
      // esperar; el resto de promesas sueltas sí se marcan.
      '@typescript-eslint/no-floating-promises': [
        'error',
        {
          allowForKnownSafeCalls: [
            {
              from: 'package',
              name: ['invalidateQueries', 'refetchQueries'],
              package: '@tanstack/query-core',
            },
            {
              from: 'package',
              name: 'NavigateFunction',
              package: 'react-router',
            },
          ],
        },
      ],
      // Handlers async en onClick/onSubmit son normales en React: cada uno
      // gestiona sus errores dentro.
      '@typescript-eslint/no-misused-promises': [
        'error',
        { checksVoidReturn: { attributes: false } },
      ],
    },
  },
  {
    // Arnés manual, fuera de los tsconfig.
    files: ['verify/**'],
    extends: [tseslint.configs.disableTypeChecked],
  },
  {
    // En tests los mocks y `expect(obj.method)` hacen saltar estas reglas
    // sin aportar nada.
    files: ['**/*.test.{ts,tsx}', 'src/test/**', 'e2e/**'],
    rules: {
      '@typescript-eslint/no-unsafe-assignment': 'off',
      '@typescript-eslint/no-unsafe-member-access': 'off',
      '@typescript-eslint/no-unsafe-call': 'off',
      '@typescript-eslint/no-unsafe-return': 'off',
      '@typescript-eslint/unbound-method': 'off',
      '@typescript-eslint/require-await': 'off',
      '@typescript-eslint/no-base-to-string': 'off',
      '@typescript-eslint/restrict-template-expressions': 'off',
      '@typescript-eslint/prefer-promise-reject-errors': 'off',
      '@typescript-eslint/no-unnecessary-type-assertion': 'off',
    },
  },
])
