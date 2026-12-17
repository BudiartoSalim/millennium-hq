'use strict';
// millennium's module guard, which the engine puts before every script it
// runs with node for TypeScript. A genuine compiler asks for modules of its
// own choosing (source-map-support, @microsoft/typescript-etw,
// ./compiler-debug), which Node would look for in folders an agent may have
// written; whatever the environment says, node loads no module but Node's
// built-in ones and the files the script allows with allowModule.
const allowModule = (() => {
  const fs = require('node:fs');
  const Module = require('node:module');
  const allowed = new Set();
  const load = Module._load;
  Module._load = function guardedLoad(request, parent, isMain) {
    if (!Module.isBuiltin(request) && !allowed.has(Module._resolveFilename(request, parent, isMain))) {
      const err = new Error(`Cannot find module '${request}': millennium loads no module but Node's own and the compiler's`);
      err.code = 'MODULE_NOT_FOUND';
      throw err;
    }
    return load.apply(this, arguments);
  };
  // Node names a module by its real path, so that is what is allowed.
  return (file) => allowed.add(fs.realpathSync(file));
})();
