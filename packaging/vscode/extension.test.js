'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');

test('VS Code extension manifest and verification output label use 42 DoD Gates', () => {
	const pkg = JSON.parse(fs.readFileSync(path.join(__dirname, 'package.json'), 'utf8'));
	const verifyCmd = (pkg.contributes?.commands || []).find((c) => c.command === 'nomos.verify');
	assert.equal(verifyCmd?.title, 'Verify Workspace (42 DoD Gates)');

	const extSrc = fs.readFileSync(path.join(__dirname, 'extension.js'), 'utf8');
	assert.equal(extSrc.includes('Nomos Verify (42 DoD Gates)'), true);
	assert.equal(extSrc.includes('42 AST Gates'), false);
});
