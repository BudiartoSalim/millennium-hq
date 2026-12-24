// Runs a script the engine wrote to a file: on Windows a command line holds
// at most 32,767 characters, too few for the analyzer, so only the guard and
// this go on it, as `node -e <guard and this> -- <file> <sha256>
// <arguments>`. The file is in a private place of the engine's. These two
// are taken out of process.argv, so the script finds its arguments from
// process.argv[1] on, as after -e. node runs the bytes it read only when they
// are the script, whoever changed the file after the engine checked it. The
// script runs as strict code, as it would after the guard, with the require
// of -e and allowModule.
(() => {
  const [file, sha256] = process.argv.splice(1, 2);
  const fs = require('node:fs');
  // Only a regular file is read: a link could lead to one that never ends.
  const source = fs.lstatSync(file).isFile() ? fs.readFileSync(file) : null;
  if (source === null || require('node:crypto').createHash('sha256').update(source).digest('hex') !== sha256) {
    throw new Error(`millennium runs no script but its own, and ${file} is not the one the engine wrote; run the check again`);
  }
  const wrapped = `(function (require, allowModule) { 'use strict'; ${source.toString('utf8')}\n})`;
  require('node:vm').runInThisContext(wrapped, { filename: file })(require, allowModule);
})();
