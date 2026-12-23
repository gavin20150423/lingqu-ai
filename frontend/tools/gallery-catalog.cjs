// Load the same revision-pinned public sources as the gallery, without a dev server.
const fs = require('node:fs')
const path = require('node:path')
const ts = require('typescript')
const base = path.resolve(__dirname, '../src/components/video/workflows')
function entry(name) {
  const code = fs.readFileSync(path.resolve(base, name + '.ts'), 'utf8')
  const output = ts.transpileModule(code, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  })
  const exports = {}
  new Function('exports', 'require', output.outputText)(exports, entry)
  return exports
}
module.exports = entry('published')
