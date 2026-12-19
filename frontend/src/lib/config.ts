// Project identity and navigation.
export const app = {
	name: 'research-companion', // must match appName in main.go
	brand: 'RESEARCH_COMPANION_', // top-bar brand block; NEONDECK brands end in "_"
	nav: [
		{ label: 'Project', zh: '项目', href: '#/' },
		{ label: 'Library', zh: '文献', href: '#/library' },
		{ label: 'Code', zh: '代码', href: '#/code' },
		{ label: 'Runs', zh: '实验', href: '#/runs' },
		{ label: 'Analysis', zh: '分析', href: '#/analysis' },
		{ label: 'Paper', zh: '论文', href: '#/paper' },
		{ label: 'Settings', zh: '设置', href: '#/settings' }
	]
};
