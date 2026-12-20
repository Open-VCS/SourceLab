import { describe, expect, it } from 'vitest';
import { type Ranges, lineHeight, linkedLine, paneFor, ribbonPath, visibleGroups } from '../src/lib/dashboard/merge-pane';

describe('pinned merge panes', () => {
  const ranges: Ranges = [{source:{start:2,count:1},target:{start:3,count:2}},
    {source:{start:4,count:0},target:{start:6,count:1}}];
  const left = paneFor('source only\nshared\nleft\nafter\nend', ranges, 'source');
  const right = paneFor('target only\nextra\nshared\nright 1\nright 2\nafter\nadded\nend\n', ranges, 'target');
  it('shows only physical side lines, keeping inserted empty alternatives unnumbered', () => {
    expect(left.lines).toEqual(['source only','shared','left','after','end']);
    expect(right.lines.at(-1)).toBe('end');
    expect(left.blocks).toEqual([{hunk:0,top:2,end:3,ghost:false,added:false},{hunk:1,top:4,end:5,ghost:true,added:true}]);
    const rows = visibleGroups(left,0,300).flatMap(group => group.rows);
    expect(rows.map(row => row.line)).toEqual([0,1,2,3,null,4]);
    expect(rows[4]).toEqual({line:null,text:''});
    expect(rows.filter(row => row.line !== null).map(row => row.text)).toEqual(left.lines);
  });
  it('maps both ends of each real change without reusing scroll interpolation for ribbons', () => {
    expect(linkedLine(left,right,2)).toBe(3); expect(linkedLine(left,right,3)).toBe(5);
    expect(linkedLine(left,right,4.5)).toBe(6.5);
    expect(ribbonPath(10,30,50,90)).toBe('M0 10 C32 10 28 50 60 50 L60 90 C28 90 32 30 0 30 Z');
  });
  it('does not fabricate rows for an unplaced conflict or a final newline', () => {
    expect(paneFor('',[undefined],'source')).toEqual({blocks:[],lines:[],height:0});
    expect(paneFor('x\n\n',[undefined],'source').lines).toEqual(['x','']);
    expect(paneFor('a\r\nb\r',[],'source').lines).toEqual(['a','b\r']);
  });
  it('bounds DOM work and preserves line numbers when jumping deep into a file', () => {
    const pane = paneFor('x\n'.repeat(100_000), [], 'source');
    const rows = visibleGroups(pane,90_000*lineHeight,350).flatMap(group=>group.rows);
    expect(rows.length).toBeLessThan(30); expect(rows[0]?.line).toBe(89_996);
  });
});
