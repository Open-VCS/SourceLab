import { expect, test } from 'vitest';
import { assembled, choose, conflicts, hunkLine, startDraft, unresolved } from '../src/lib/dashboard/conflict-draft';

const source = 'source\r\n';
const target = 'target\r\n';
const draft = () => startDraft({path:'file', source, target, segments:[
  {kind:'clean',text:'shared\r\nsource-only\r\n'}, {kind:'conflict',source,target},
  {kind:'clean',text:'target-only\r\n'}, {kind:'conflict',source:'',target:'tail'},
]});
test('chooses independently and preserves clean changes, CRLF, empty sides and missing final newline', () => {
  const initial = draft();
  expect(conflicts(initial)).toHaveLength(2);
  expect(hunkLine(initial,0)).toBe(2);
  expect(assembled(initial)).toContain('<<<<<<< Source');
  expect(unresolved(initial)).toBe(2);
  const one = choose(initial,0,'target');
  expect(unresolved(one)).toBe(1);
  expect(hunkLine(one,1)).toBe(4);
  expect(assembled(choose(one,1,'source'))).toBe('shared\r\nsource-only\r\ntarget\r\ntarget-only\r\n');
  const mixed = choose(choose(one,0,'source'),1,'target');
  expect(assembled(mixed)).toBe('shared\r\nsource-only\r\nsource\r\ntarget-only\r\ntail');
  expect(unresolved(mixed)).toBe(0);
});
test('manual content cannot be clobbered by a side choice; even partial generated markers block review', () => {
  const initial = draft();
  const manual = {...initial,manual:`custom\n======= ${initial.token}2]\n`};
  expect(choose(manual,1,'source')).toBe(manual);
  expect(unresolved(manual)).toBe(1);
  expect(unresolved({...manual,manual:'custom\n=======\n'})).toBe(0);
});
test('legitimate marker-looking text survives manual edit and intentionally empty content remains explicit', () => {
  const text = '<<<<<<< Source · conflict 1\n=======\n';
  const d = startDraft({path:'file',source:text,target:'',segments:[{kind:'conflict',source:text,target:''}]});
  expect(d.token).not.toBe('· conflict ');
  expect(unresolved({...d,manual:text})).toBe(0);
  const e = choose(d,0,'target');
  expect(assembled(e)).toBe(''); expect(e.reviewing).toBe(false);
});
test('no two-way fallback claims to know conflict locations; clean-only three-way output is reviewable', () => {
  const old = startDraft({path:'f',source:'source',target:'target'});
  expect(old.manualOnly).toBe(true); expect(unresolved(old)).toBe(1);
  const clean = startDraft({path:'f',source:'x',target:'y',segments:[{kind:'clean',text:'xy'}]});
  expect(clean.manualOnly).toBe(false); expect(assembled(clean)).toBe('xy'); expect(unresolved(clean)).toBe(0);
  expect(clean.reviewing).toBe(false);
});
