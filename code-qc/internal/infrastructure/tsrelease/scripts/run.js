// Runs a script the engine wrote to a file: on Windows a command line holds
// at most 32,767 characters, too few for the analyzer, so only the guard and
// this go on it, as `node -e <guard and this> -- <file> <sha256> <temporary
// folder> <arguments>`. The temporary folder is the fresh one the engine
// wrote the file in, '' when it kept it in a private place. These three are
// taken out of process.argv, so the script finds its arguments from
// process.argv[1] on, as after -e. node runs the bytes it read only when they
// are the script, whoever changed the file after the engine checked it, and
// removes the temporary folder once it has read it. The script runs as strict
// code, as it would after the guard, with the require of -e and allowModule.
(() => {
  const [file, sha256, temporary] = process.argv.splice(1, 3);
  const fs = require('node:fs');
  let source = null;
  try {
    // Only a regular file is read: a link could lead to one that never ends.
    if (fs.lstatSync(file).isFile()) source = fs.readFileSync(file);
  } finally {
    if (temporary !== '') fs.rmSync(temporary, { recursive: true, force: true });
  }
  if (source === null || require('node:crypto').createHash('sha256').update(source).digest('hex') !== sha256) {
    throw new Error(`millennium runs no script but its own, and ${file} is not the one the engine wrote; run the check again`);
  }
  const wrapped = `(function (require, allowModule) { 'use strict'; ${source.toString('utf8')}\n})`;
  require('node:vm').runInThisContext(wrapped, { filename: file })(require, allowModule);
})();
