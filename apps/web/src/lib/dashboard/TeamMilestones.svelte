<script lang="ts">
  import { untrack } from 'svelte';
  import { authState } from '$lib/auth.svelte';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { listTeamMilestones, listMilestoneIssues, createTeamMilestone, updateTeamMilestone, linkMilestoneIssue,
    type TeamMilestone, type MilestoneIssue, type MilestonePage } from '$lib/api/team-milestones';
  let {teamId}: {teamId:string} = $props();
  let milestones = $state<MilestonePage<TeamMilestone>>(), selected = $state<string>();
  let rows = $state<MilestonePage<MilestoneIssue>>(), matches = $state<MilestonePage<MilestoneIssue>>();
  let page = $state(1), issuePage = $state(1), searchPage = $state(1);
  let busy = $state(false), error = $state(''), title = $state(''), editTitle = $state(''), query = $state(''), searched = $state('');
  const current = $derived(milestones?.items.find(m => m.id === selected));
  const canManage = $derived(Boolean(milestones?.can_manage && instanceInfo.repositoryWritesEnabled));
  let epoch = 0;
  async function run(fn: (ticket:number)=>Promise<void>) {
    const ticket=++epoch; busy=true; error='';
    try {await fn(ticket);}
    catch(cause){if(ticket===epoch){error=cause instanceof Error?cause.message:'Could not load team milestones.';milestones=undefined;rows=undefined;matches=undefined;selected=undefined;}}
    finally {if(ticket===epoch)busy=false;}
  }
  async function refresh(ticket:number) {
    const list=await listTeamMilestones(teamId,page);
    if(ticket!==epoch)return;
    milestones=list;
    const m=list.items.find(i=>i.id===selected);
    if(!m){selected=undefined; rows=undefined; matches=undefined;return;}
    editTitle=m.title;
    const items=await listMilestoneIssues(teamId,m.id,issuePage);
    if(ticket===epoch)rows=items;
  }
  function load() { return run(refresh); }
  $effect(()=>{
    const identity=authState.user?.id;
    const currentTeam=teamId;untrack(()=>{page=1;issuePage=1;searchPage=1;milestones=undefined;selected=undefined;rows=undefined;matches=undefined;query='';searched='';title='';error='';busy=false;if(currentTeam&&identity)void load();});
    return ()=>{++epoch;};
  });
  function choose(m:TeamMilestone){selected=m.id;issuePage=1;searchPage=1;query='';searched='';rows=undefined;matches=undefined;editTitle=m.title;void load();}
  function mutate(fn:()=>Promise<unknown>, after?:()=>void){
    void run(async ticket=>{await fn();if(ticket!==epoch)return;after?.();matches=undefined;searched='';searchPage=1;await refresh(ticket);});
  }
  function search(term:string,number:number) {
    if(!current||!term)return;
    const id=current.id;
    void run(async ticket=>{const result=await listMilestoneIssues(teamId,id,number,term);if(ticket===epoch){matches=result;searched=term;searchPage=number;}});
  }
</script>
<section aria-label="Team milestones" aria-busy={busy}>
  <h2>Team milestones</h2>
  <p>Track issues across this team’s repositories. Progress counts only issues you can read.</p>
  {#if instanceInfo.readOnly}<p>This instance is read-only. You can browse milestones, but cannot change them.</p>{/if}
  {#if error}<p role="alert">{error}</p><button type="button" onclick={load}>Reload milestones</button>{/if}
  {#if !milestones && busy}<p role="status">Loading milestones…</p>{/if}
  {#if milestones}
    {#if canManage}
      <form onsubmit={e=>{e.preventDefault();mutate(()=>createTeamMilestone(teamId,title.trim()),()=>{title='';page=1;});}}>
        <label>New milestone title <input required maxlength="255" bind:value={title} /></label>
        <button type="submit" disabled={busy||!title.trim()}>Create milestone</button>
      </form>
    {/if}
    {#if !milestones.items.length}<p>No milestones on this page.</p>{/if}
    <ul>{#each milestones.items as m (m.id)}
      <li><button type="button" disabled={busy} aria-pressed={selected===m.id} onclick={()=>choose(m)}>{m.title}</button>
        <span>{m.state} · {m.closed} of {m.total} visible issues closed</span></li>
    {/each}</ul>
    {@render pager('Milestone pages',page,milestones.has_more,(n)=>{page=n;selected=undefined;rows=undefined;matches=undefined;void load();})}
    {#if current}
      {@const m=current}
      <h3>{m.title}</h3>
      {#if canManage}
        <form onsubmit={e=>{e.preventDefault();mutate(()=>updateTeamMilestone(teamId,m,editTitle.trim(),m.state));}}>
          <label>Milestone title <input required maxlength="255" bind:value={editTitle} /></label>
          <button type="submit" disabled={busy||!editTitle.trim()||editTitle.trim()===m.title}>Rename</button>
          <button type="button" disabled={busy} onclick={()=>mutate(()=>updateTeamMilestone(teamId,m,m.title,m.state==='open'?'closed':'open'))}>{m.state==='open'?'Close':'Reopen'} milestone</button>
        </form>
      {/if}
      {#if rows}
        {#if !rows.items.length}<p>No visible issues on this page.</p>{/if}
        <ul>{#each rows.items as issue (issue.issue_id)}
          <li><a href={'/'+encodeURIComponent(issue.repository_owner)+'/'+encodeURIComponent(issue.repository_slug)+'/issues/'+issue.issue_id}>{issue.repository_owner}/{issue.repository_slug}{issue.work_number ? `#${issue.work_number}` : ''}: {issue.title}</a>
            <span>{issue.state}</span>
            {#if canManage && m.state==='open' && issue.can_manage}<button type="button" aria-label={'Remove '+issue.title} disabled={busy} onclick={()=>mutate(()=>linkMilestoneIssue(teamId,m.id,issue.issue_id,false))}>Remove</button>{/if}</li>
        {/each}</ul>
        {@render pager('Linked issue pages',issuePage,rows.has_more,(n)=>{issuePage=n;void load();})}
      {/if}
      {#if canManage && m.state==='open'}
        <form onsubmit={e=>{e.preventDefault();search(query.trim(),1);}}>
          <label>Find an issue to add <input type="search" required maxlength="256" bind:value={query} /></label>
          <button type="submit" disabled={busy||!query.trim()}>Search issues</button>
        </form>
        {#if matches}
          {#if !matches.items.length}<p role="status">No matching issues available to add.</p>{/if}
          <ul>{#each matches.items as issue (issue.issue_id)}
            <li><span>{issue.repository_owner}/{issue.repository_slug}{issue.work_number ? `#${issue.work_number}` : ''}: {issue.title}</span>
              <button type="button" aria-label={'Add '+issue.title} disabled={busy} onclick={()=>mutate(()=>linkMilestoneIssue(teamId,m.id,issue.issue_id,true))}>Add issue</button></li>
          {/each}</ul>
          {@render pager('Search result pages',searchPage,matches.has_more,(n)=>search(searched,n))}
        {/if}
      {/if}
    {/if}
  {/if}
</section>
{#snippet pager(label:string, number:number, more:boolean, move:(n:number)=>void)}
  {#if number>1||more}<nav aria-label={label}><button type="button" disabled={busy||number<=1} onclick={()=>move(number-1)}>Previous</button><span>Page {number}</span><button type="button" disabled={busy||!more} onclick={()=>move(number+1)}>Next</button></nav>{/if}
{/snippet}
<style>
  section { display:grid; gap:var(--space-3); min-width:0; }
  h2,h3,p,ul { margin:0; }
  ul { list-style:none; padding:0; }
  li,form,nav { display:flex; align-items:center; flex-wrap:wrap; gap:var(--space-2); padding-block:var(--space-1); }
  li { border-bottom:1px solid var(--color-line-2); }
  a,span,button { overflow-wrap:anywhere; }
  label { display:grid; gap:var(--space-1); min-width:0; }
  input,button { box-sizing:border-box; max-width:100%; min-height:40px; padding:var(--space-1) var(--space-2); border:var(--border-width) solid var(--color-line-2); border-radius:var(--radius-control); background:var(--color-surface-1); color:var(--color-ink-1); }
  button { width:fit-content;cursor:pointer; } button:disabled { opacity:.55; cursor:default; }
  [aria-pressed='true'] { border-color:var(--color-signal-1); } p[role='alert'] {color:var(--color-status-error);}
</style>
