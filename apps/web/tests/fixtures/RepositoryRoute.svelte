<script lang="ts">
  import type { Component } from 'svelte';
  import RepositoryLayout from '../../src/routes/[username]/[reponame]/+layout.svelte';

  let { Page }: { Page: Component } = $props();
</script>

<RepositoryLayout>
  <Page />
</RepositoryLayout>
