<script lang="ts">
	import { page } from '$app/stores';
	import { onMount } from 'svelte';
	import ClaimBanner from '$lib/motor/components/ClaimBanner.svelte';

	import GameNav from '@drbrain/ui/components/GameNav.svelte';
	import { games } from '@drbrain/ui/catalog';
	const game = games.find((item) => item.id === 'motor')!;

	let { children } = $props();

	const navItems = [
		{ href: '/motor', label: 'Play' },
		{ href: '/motor/maps', label: 'Maps' },
		{ href: '/motor/leaderboard', label: 'Leaderboard' },
		{ href: '/motor/runs', label: 'My runs' },
		{ href: '/motor/sessions', label: 'Sessions' },
		{ href: '/motor/learn', label: 'How it works' },
		{ href: '/motor/editor', label: 'Editor' }
	];

	function isActive(href: string, pathname: string): boolean {
		if (href === '/motor') return pathname === '/motor' || pathname.startsWith('/motor/play/');
		if (href === '/motor/sessions')
			return (
				pathname.startsWith('/motor/sessions') ||
				pathname.startsWith('/motor/watch/') ||
				pathname.startsWith('/motor/multi')
			);
		if (href === '/motor/maps') return pathname === '/motor/maps' || pathname.startsWith('/motor/map/');
		return pathname === href || pathname.startsWith(`${href}/`);
	}


	onMount(() => {
		// The header and footer live outside this div, so the green brand tokens are set on <html>.
		document.documentElement.setAttribute('data-game', 'motor');
		return () => {
			document.documentElement.removeAttribute('data-game');
		};
	});
</script>

<div class="suite-game" data-game="motor">
	<GameNav {game} tabs={navItems} active={(href) => isActive(href, $page.url.pathname)} />
	<ClaimBanner />
	{@render children()}
</div>
