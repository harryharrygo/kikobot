(() => {
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  // Enable progressive scroll reveal only after script loads
  if (!reducedMotion && 'IntersectionObserver' in window) {
    document.documentElement.classList.add('js-ready');
    const reveals = document.querySelectorAll('.reveal');
    const io = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            entry.target.classList.add('is-visible');
            io.unobserve(entry.target);
          }
        }
      },
      { threshold: 0.12, rootMargin: '0px 0px -40px 0px' },
    );
    reveals.forEach((el) => io.observe(el));
  }

  // ==================== HEADER SURFACE & LIGHT CHAPTER ADAPTATION ====================
  const header = document.getElementById('siteHeader');
  const lightSections = Array.from(document.querySelectorAll('.chapter-light, .chapter-porcelain'));
  const appStage = document.getElementById('appStage');

  let scrollTicking = false;
  function updateOnScroll() {
    scrollTicking = false;
    const y = window.scrollY || window.pageYOffset;

    if (header) {
      header.classList.toggle('is-scrolled', y > 24);
      const navMid = 30;
      const overLight = lightSections.some((sec) => {
        const rect = sec.getBoundingClientRect();
        return rect.top <= navMid && rect.bottom > navMid;
      });
      header.classList.toggle('is-light-nav', overLight);
    }

    // Keynote scroll flattening on the hero desktop stage
    if (appStage && !reducedMotion && window.innerWidth > 960) {
      const progress = Math.min(Math.max(y / 420, 0), 1);
      const tilt = (1 - progress) * 4.5;
      const scale = 0.985 + progress * 0.015;
      appStage.style.setProperty('--stage-tilt', `${tilt.toFixed(2)}deg`);
      appStage.style.setProperty('--stage-scale', scale.toFixed(4));
    }
  }

  window.addEventListener(
    'scroll',
    () => {
      if (!scrollTicking) {
        scrollTicking = true;
        window.requestAnimationFrame(updateOnScroll);
      }
    },
    { passive: true },
  );
  updateOnScroll();

  // ==================== SUBTLE HERO GAZE & AMBIENT HALO ====================
  const heroSection = document.getElementById('stage');
  const heroEyes = document.getElementById('heroEyes');
  const heroHalo = document.getElementById('heroHalo');

  if (heroSection && !reducedMotion) {
    heroSection.addEventListener('pointermove', (e) => {
      if (e.pointerType === 'touch') return;
      const rect = heroSection.getBoundingClientRect();
      const nx = (e.clientX - rect.left) / rect.width - 0.5;
      const ny = (e.clientY - rect.top) / rect.height - 0.5;

      if (heroEyes) {
        const dx = (nx * 14).toFixed(1);
        const dy = (ny * 9).toFixed(1);
        heroEyes.setAttribute('transform', `translate(${214 + Number(dx)} ${163 + Number(dy)}) rotate(-17)`);
      }

      if (heroHalo) {
        const hx = (nx * 44).toFixed(1);
        const hy = (ny * 26).toFixed(1);
        heroHalo.style.transform = `translate3d(calc(-50% + ${hx}px), ${hy}px, 0)`;
      }
    });

    heroSection.addEventListener('pointerleave', () => {
      if (heroEyes) {
        heroEyes.setAttribute('transform', 'translate(214 163) rotate(-17)');
      }
      if (heroHalo) {
        heroHalo.style.transform = 'translate3d(-50%, 0, 0)';
      }
    });
  }

  // ==================== INTERACTIVE HERO STAGE SCENES ====================
  const SCENES = {
    refactor: {
      botKey: 'kiko',
      botName: 'Kiko',
      workspace: '~/workspace/kikobot',
      userMsg: '把支付回调模块的重试逻辑改成幂等实现，并补齐单元测试。',
      botIntro: '已定位到 3 个相关文件。这项任务适合交由本机 Codex 在当前工作区完成改造并运行测试。',
      agentName: 'Codex · ACP 本地会话',
      agentState: '已完成 · 4.2s',
      agentTrace:
        'read  backend/internal/pay/webhook.go\nedit  backend/internal/pay/webhook.go (+42 -11)\nbash  go test ./internal/pay/...  PASS (12/12)',
      botSummary: '幂等键校验与事务锁已落盘，12 项回归测试全部通过。你可以直接在右侧工作区查看差异。',
      hint: '给 Kiko 发消息，或直接派发给本机 Codex',
    },
    audit: {
      botKey: 'analyst',
      botName: '仓库巡检官',
      workspace: '~/workspace/api-gateway',
      userMsg: '检查昨晚合并的 4 个 PR，排查是否有未受保护的外部回调接口。',
      botIntro: '已通过 GitHub 连接器拉取最新变更，并分派给本机 Claude Code 做跨文件调用链分析。',
      agentName: 'Claude Code · ACP 本地会话',
      agentState: '已完成 · 6.8s',
      agentTrace:
        'mcp   github.list_pull_requests (4 merged)\nread  routes/hooks.ts, middleware/verify.ts\nfind  1 条路径缺失签名校验：POST /v2/hooks/sync',
      botSummary: '已在 PR #418 中发现一处遗漏签名中间件的入口，修复补丁已写入本地草稿分支等待确认。',
      hint: '向仓库巡检官追问细节，或直接创建修复 PR',
    },
    im: {
      botKey: 'ops',
      botName: '飞书值守群',
      workspace: '~/.kikobot/groups/release-ops',
      userMsg: '@代码工程师 @仓库巡检官 飞书群反馈导出报表偶发超时，先查日志再给修复方案。',
      botIntro: '已通过飞书 WebSocket 同步群消息并自动触发两位 Bot 协同接力，调用本机 AGY 定位慢查询。',
      agentName: 'AGY · 协同派发会话',
      agentState: '已完成 · 5.4s',
      agentTrace:
        'grep  logs/worker.log "export timeout"\nedit  sql/report_export.sql (补充联合索引)\nsync  已将结论与耗时对比回传至飞书值守群',
      botSummary: '根因是导出查询缺少时间与租户联合索引。迁移脚本已生成，诊断摘要已同步回复到飞书群。',
      hint: '输入 @ 呼叫群内任意 Bot 协同处理',
    },
  };

  const sceneTabs = document.querySelectorAll('[data-scene]');
  const stageStream = document.getElementById('stageStream');
  const stageBotName = document.getElementById('stageBotName');
  const stageWorkspace = document.getElementById('stageWorkspace');
  const stageUserMsg = document.getElementById('stageUserMsg');
  const stageBotIntro = document.getElementById('stageBotIntro');
  const stageAgentName = document.getElementById('stageAgentName');
  const stageAgentState = document.getElementById('stageAgentState');
  const stageAgentTrace = document.getElementById('stageAgentTrace');
  const stageBotSummary = document.getElementById('stageBotSummary');
  const stageComposerHint = document.getElementById('stageComposerHint');
  const mockBotItems = document.querySelectorAll('[data-bot]');

  function applyScene(key) {
    const data = SCENES[key];
    if (!data || !stageStream) return;

    sceneTabs.forEach((tab) => {
      const active = tab.dataset.scene === key;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', String(active));
    });

    mockBotItems.forEach((el) => {
      el.classList.toggle('is-selected', el.dataset.bot === data.botKey);
    });

    stageStream.classList.add('is-swapping');
    window.setTimeout(() => {
      if (stageBotName) stageBotName.textContent = data.botName;
      if (stageWorkspace) stageWorkspace.textContent = data.workspace;
      if (stageUserMsg) stageUserMsg.textContent = data.userMsg;
      if (stageBotIntro) stageBotIntro.textContent = data.botIntro;
      if (stageAgentName) stageAgentName.textContent = data.agentName;
      if (stageAgentState) stageAgentState.textContent = data.agentState;
      if (stageAgentTrace) stageAgentTrace.textContent = data.agentTrace;
      if (stageBotSummary) stageBotSummary.textContent = data.botSummary;
      if (stageComposerHint) stageComposerHint.textContent = data.hint;
      stageStream.classList.remove('is-swapping');
    }, reducedMotion ? 0 : 140);
  }

  sceneTabs.forEach((tab) => {
    tab.addEventListener('click', () => applyScene(tab.dataset.scene));
  });

  // ==================== INTERACTIVE ACP ROUTING CANVAS ====================
  const ROUTES = {
    kiko: {
      title: 'Kiko',
      desc: '根据任务复杂度自动判断是否自主处理，或分派给本机专业执行器。',
      policy: '调度策略：自主判断，按擅长领域热复用 ACP 会话',
      agents: ['codex', 'claude'],
    },
    engineer: {
      title: '代码工程师',
      desc: '深度工程与大规模跨仓库重构时，优先启用本机编程与自主研究执行器。',
      policy: '调度策略：优先派发 Codex、Claude Code 与 AGY',
      agents: ['codex', 'claude', 'agy'],
    },
    workspace: {
      title: '桌面协作者',
      desc: '围绕本机文档、多步骤资料整理与系统工具流进行自动化编排。',
      policy: '调度策略：结合 AGY 与 WorkBuddy 完成桌面任务',
      agents: ['agy', 'workbuddy'],
    },
  };

  const routeTabs = document.querySelectorAll('[data-route]');
  const routeBotTitle = document.getElementById('routeBotTitle');
  const routeBotDesc = document.getElementById('routeBotDesc');
  const routeBotPolicy = document.getElementById('routeBotPolicy');

  function applyRoute(key) {
    const cfg = ROUTES[key];
    if (!cfg) return;

    routeTabs.forEach((tab) => {
      const active = tab.dataset.route === key;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', String(active));
    });

    if (routeBotTitle) routeBotTitle.textContent = cfg.title;
    if (routeBotDesc) routeBotDesc.textContent = cfg.desc;
    if (routeBotPolicy) routeBotPolicy.textContent = cfg.policy;

    const litSet = new Set(cfg.agents);
    document.querySelectorAll('[data-wire]').forEach((el) => {
      el.classList.toggle('is-lit', litSet.has(el.dataset.wire));
    });
    document.querySelectorAll('[data-pulse]').forEach((el) => {
      el.classList.toggle('is-lit', litSet.has(el.dataset.pulse));
    });
    document.querySelectorAll('[data-node]').forEach((el) => {
      el.classList.toggle('is-lit', litSet.has(el.dataset.node));
    });
    document.querySelectorAll('[data-agent]').forEach((el) => {
      el.classList.toggle('is-lit', litSet.has(el.dataset.agent));
    });
  }

  routeTabs.forEach((tab) => {
    tab.addEventListener('click', () => applyRoute(tab.dataset.route));
  });
  applyRoute('kiko');

  // ==================== INTERACTIVE ECOSYSTEM MATRIX ====================
  const ECOSYSTEM = {
    channels: [
      {
        name: '飞书 WebSocket',
        desc: '本地直连飞书开放平台长连接，无需公网域名与回调服务器，单聊与群聊实时同步至对应 Bot 话题。',
      },
      {
        name: '钉钉 Stream',
        desc: '基于钉钉官方 Stream 协议免穿透接入，外部消息直接驱动本机 Pi 与 ACP 执行器干活并回传结果。',
      },
      {
        name: '企业微信智能机器人',
        desc: '通过官方 WebSocket 长连接双向互通，在工作群里直接调用你本机已配置好的代码仓与分析能力。',
      },
      {
        name: 'Telegram 长轮询',
        desc: '填入 Bot Token 即刻启动长轮询接入，出门在外也能在手机上安排办公室电脑上的 Agent 完成任务。',
      },
    ],
    connectors: [
      {
        name: 'GitHub 与代码托管',
        desc: '浏览器一键设备登录授权，按 Bot 独立分配权限，直接读取仓库、审阅 PR 与检索议题。',
      },
      {
        name: 'Gmail 与日常协作',
        desc: '内置 OAuth 一键登录流程，支持 Notion、Linear、Sentry 与 Atlassian 等常用工作平台直连。',
      },
      {
        name: '本地 Skills 技能库',
        desc: '在线编写或直接关联本机目录中的 SKILL.md，聊天时输入斜杠指令即刻按规范流程执行。',
      },
      {
        name: 'MCP 标准协议扩展',
        desc: '完整兼容 stdio 与 Streamable HTTP 两种传输方式，按需挂载外部数据与私有工具服务。',
      },
    ],
  };

  const ecoTabs = document.querySelectorAll('[data-eco]');
  const ecoGrid = document.getElementById('ecoGrid');

  function applyEco(key) {
    const items = ECOSYSTEM[key];
    if (!items || !ecoGrid) return;

    ecoTabs.forEach((tab) => {
      const active = tab.dataset.eco === key;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', String(active));
    });

    ecoGrid.classList.add('is-swapping');
    window.setTimeout(() => {
      ecoGrid.innerHTML = items
        .map(
          (item) =>
            `<article class="eco-cell"><h3 class="eco-name">${item.name}</h3><p class="eco-desc">${item.desc}</p></article>`,
        )
        .join('');
      ecoGrid.classList.remove('is-swapping');
    }, reducedMotion ? 0 : 140);
  }

  ecoTabs.forEach((tab) => {
    tab.addEventListener('click', () => applyEco(tab.dataset.eco));
  });

  // ==================== ONE-CLICK TERMINAL COPY ====================
  const copyBtn = document.getElementById('copyBtn');
  const startCmd = document.getElementById('startCmd');
  let copyTimer = null;

  if (copyBtn && startCmd) {
    copyBtn.addEventListener('click', async () => {
      const text = startCmd.textContent.trim();
      try {
        await navigator.clipboard.writeText(text);
      } catch {
        const area = document.createElement('textarea');
        area.value = text;
        area.setAttribute('readonly', '');
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        document.execCommand('copy');
        document.body.removeChild(area);
      }

      copyBtn.textContent = '已复制';
      copyBtn.classList.add('is-copied');
      if (copyTimer) window.clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => {
        copyBtn.textContent = '复制命令';
        copyBtn.classList.remove('is-copied');
      }, 2000);
    });
  }
})();
