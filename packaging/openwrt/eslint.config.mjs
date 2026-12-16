// ESLint configuration for the LuCI JavaScript of luci-app-omniviewplus.
// Run from packaging/openwrt: npx --yes eslint@10.16.0 luci-app-omniviewplus/htdocs
//
// LuCI loads every file as the body of a function whose parameters are the
// modules named in its 'require ...' directives. A top-level return is
// therefore valid, and those module names are in scope.
const luciGlobals = {
  L: 'readonly',
  E: 'readonly',
  _: 'readonly',
  N_: 'readonly',
  baseclass: 'readonly',
  view: 'readonly',
  form: 'readonly',
  poll: 'readonly',
  rpc: 'readonly',
  uci: 'readonly',
  ui: 'readonly',
  util: 'readonly',
  document: 'readonly',
  window: 'readonly',
  Promise: 'readonly',
  CustomEvent: 'readonly',
}

export default [
  {
    files: ['luci-app-omniviewplus/htdocs/**/*.js'],
    languageOptions: {
      ecmaVersion: 2017,
      sourceType: 'script',
      parserOptions: { ecmaFeatures: { globalReturn: true } },
      globals: luciGlobals,
    },
    linterOptions: { reportUnusedDisableDirectives: 'error' },
    rules: {
      'no-undef': 'error',
      'no-unused-vars': ['error', { args: 'none' }],
      'no-redeclare': 'error',
      'no-dupe-keys': 'error',
      'no-unreachable': 'error',
      'no-var': 'error',
      'prefer-const': 'error',
      eqeqeq: ['error', 'always', { null: 'ignore' }],
      strict: ['error', 'global'],
      'no-restricted-properties': ['error',
        { property: 'innerHTML', message: 'Set text with textContent.' },
        { property: 'outerHTML', message: 'Set text with textContent.' },
        { property: 'insertAdjacentHTML', message: 'Set text with textContent.' },
      ],
    },
  },
]
