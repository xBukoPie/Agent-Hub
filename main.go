package main

import (
	"context"
	"errors"
	"embed"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/xBukoPie/Agent-Hub/internal/agentruntime"
	"github.com/xBukoPie/Agent-Hub/internal/appservice"
	"github.com/xBukoPie/Agent-Hub/internal/builtintools"
	"github.com/xBukoPie/Agent-Hub/internal/chatservice"
	"github.com/xBukoPie/Agent-Hub/internal/config"
	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/credentialservice"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/logging"
	"github.com/xBukoPie/Agent-Hub/internal/knowledge"
	"github.com/xBukoPie/Agent-Hub/internal/integrations"
	"github.com/xBukoPie/Agent-Hub/internal/mediaasset"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/projectservice"
	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/skillservice"
	"github.com/xBukoPie/Agent-Hub/internal/swarm"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
	"github.com/xBukoPie/Agent-Hub/internal/updater"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
	"github.com/xBukoPie/Agent-Hub/internal/vaultservice"
	"github.com/xBukoPie/Agent-Hub/internal/vaultstore"
	"github.com/xBukoPie/Agent-Hub/internal/workflows"
)

// Build the frontend first with: npm --prefix frontend run build.
//
//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/tray-icon.png
var trayIcon []byte

func main() {
	logger, logFile, logPath, err := logging.Open()
	if err != nil {
		panic(err)
	}
	defer logFile.Close()

	settingsPath, err := config.DefaultPath()
	if err != nil {
		logger.Error("could not resolve application settings path", "error", err)
		os.Exit(1)
	}

	settingsStore := config.NewStore(settingsPath)
	applicationService := appservice.New(settingsStore, logger)
	updateService := updater.New(logger)

	skillsRoot, err := skillservice.DefaultStorePath()
	if err != nil {
		logger.Error("could not resolve skill storage path", "error", err)
		os.Exit(1)
	}
	skillService := skillservice.New(skillsRoot, logger)

	providerConfigPath, err := providerconfig.DefaultPath()
	if err != nil {
		logger.Error("could not resolve provider configuration path", "error", err)
		os.Exit(1)
	}
	ledgerPath := filepath.Join(filepath.Dir(settingsPath), "usage.jsonl")
	usageLedger, err := usageledger.Open(ledgerPath)
	if err != nil {
		logger.Error("could not open usage ledger", "error", err)
		os.Exit(1)
	}
	providerService := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(providerConfigPath),
		credentials.NewSystemStore(),
		logger,
		usageLedger,
		executionpolicy.Default(),
	)
	capabilityEvidenceStore, err := providerservice.OpenCapabilityEvidenceStore(filepath.Join(filepath.Dir(settingsPath), "model-capabilities.json"))
	if err != nil {
		logger.Error("could not open model capability evidence store", "error", err)
		_ = usageLedger.Close()
		os.Exit(1)
	}
	providerService.SetCapabilityEvidenceStore(capabilityEvidenceStore)
	providerService.SetSettingsStore(settingsStore)

	conversationPath := filepath.Join(filepath.Dir(settingsPath), "conversations.db")
	conversationStore, err := conversationstore.Open(conversationPath)
	if err != nil {
		logger.Error("could not open local conversation database", "error", err)
		_ = usageLedger.Close()
		os.Exit(1)
	}
	mediaAssetStore, err := mediaasset.Open(filepath.Join(filepath.Dir(settingsPath), "media-assets"), 250*1024*1024)
	if err != nil {
		logger.Error("could not open local media asset store", "error", err)
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	projectStore, err := projectstore.Open(filepath.Join(filepath.Dir(settingsPath), "projects.db"))
	if err != nil {
		logger.Error("could not open local project database", "error", err)
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	projectService := projectservice.New(projectStore, conversationStore, mediaAssetStore)
	vaultStore, err := vaultstore.Open(filepath.Join(filepath.Dir(settingsPath), "vaults.db"))
	if err != nil {
		logger.Error("could not open local Vault registry", "error", err)
		_ = projectStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	vaultService := vaultservice.New(vaultStore)
	knowledgeStore, err := knowledge.OpenAssociationStore(filepath.Join(filepath.Dir(settingsPath), "knowledge.db"))
	if err != nil {
		logger.Error("could not open local Knowledge database", "error", err)
		_ = vaultStore.Close()
		_ = projectStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	knowledgeService := knowledge.NewService(knowledgeStore, projectStore, vaultStore)
	knowledgeLifecycleMu := &sync.Mutex{}
	knowledgeService.SetLifecycleMutex(knowledgeLifecycleMu)
	projectService.SetLifecycleMutex(knowledgeLifecycleMu)
	vaultService.SetLifecycleMutex(knowledgeLifecycleMu)

	removedConversationLinks, removedMediaLinks, reconcileErr := projectService.ReconcileDanglingReferences()
	if reconcileErr != nil {
		logger.Error("could not reconcile stale Project references", "error", reconcileErr)
	} else if removedConversationLinks > 0 || removedMediaLinks > 0 {
		logger.Info("reconciled stale Project references", "conversations", removedConversationLinks, "media_assets", removedMediaLinks)
	}

	projectService.SetDeleteGuard(func(projectID string) error {
		associated, err := knowledgeStore.HasProjectAssociations(projectID)
		if err != nil {
			return err
		}
		if associated {
			return errors.New("remove the Project's Vault associations before permanently deleting it")
		}
		return nil
	})
	vaultService.SetUnregisterGuard(func(vaultID string) error {
		associated, err := knowledgeStore.HasVaultAssociations(vaultID)
		if err != nil {
			return err
		}
		if associated {
			return errors.New("remove the Vault from all Projects before unregistering it")
		}
		return nil
	})
	var app *application.App
	profileStore := agentruntime.NewProfileStore(agentruntime.DefaultProfileStorePath(settingsPath))
	agentProfileService := agentruntime.NewProfileService(profileStore)
	taskHistoryPath := filepath.Join(filepath.Dir(settingsPath), "agent-tasks.db")
	taskHistoryStore, err := agentruntime.OpenTaskHistoryStore(taskHistoryPath)
	if err != nil {
		logger.Error("could not open agent task history database", "error", err)
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	taskHistoryService := agentruntime.NewTaskHistoryService(taskHistoryStore)
	taskHistoryService.SetProjectReferenceCleaner(projectService)
	swarmDefinitionStore, err := swarm.Open(filepath.Join(filepath.Dir(settingsPath), "swarms.json"))
	if err != nil {
		logger.Error("could not open swarm definitions", "error", err)
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	swarmRunStore, err := swarm.OpenRunStore(filepath.Join(filepath.Dir(settingsPath), "swarm-runs.json"))
	if err != nil {
		logger.Error("could not open swarm run history", "error", err)
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}

	toolPermissionPath := filepath.Join(filepath.Dir(settingsPath), "tool-permissions.json")
	toolPermissions, err := toolregistry.OpenPermissionStore(toolPermissionPath)
	if err != nil {
		logger.Error("could not open tool permission store", "error", err)
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	toolAuditPath := filepath.Join(filepath.Dir(settingsPath), "tool-audit.jsonl")
	toolAudit, err := toolregistry.OpenAuditStore(toolAuditPath)
	if err != nil {
		logger.Error("could not open tool audit log", "error", err)
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	defer toolAudit.Close()
	toolRegistry := toolregistry.NewRegistry()
	if err := builtintools.Register(toolRegistry); err != nil {
		logger.Error("could not register built-in tools", "error", err)
		_ = toolAudit.Close()
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	toolAuthorizationService := toolregistry.NewService(
		toolRegistry,
		toolPermissions,
		usageLedger,
		toolAudit,
		providerService.GetExecutionPolicy,
	)

	integrationStore, err := integrations.OpenStore(filepath.Join(filepath.Dir(settingsPath), "integrations.json"))
	if err != nil {
		logger.Error("could not open integration store", "error", err)
		_ = toolAudit.Close()
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	integrationService := integrations.NewService(integrationStore)
	integrationService.SetToolAuthorizationService(toolAuthorizationService)

	workflowStore, err := workflows.OpenStore(filepath.Join(filepath.Dir(settingsPath), "workflows.json"))
	if err != nil {
		logger.Error("could not open workflow definition store", "error", err)
		_ = toolAudit.Close()
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	workflowScheduleStore, err := workflows.OpenScheduleStore(filepath.Join(filepath.Dir(settingsPath), "workflow-schedules.json"))
	if err != nil {
		logger.Error("could not open workflow schedule store", "error", err)
		_ = toolAudit.Close()
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	workflowService := workflows.NewService(workflowStore, profileStore)
	workflowLifecycleMu := &sync.Mutex{}
	workflowService.SetLifecycleMutex(workflowLifecycleMu)
	workflowService.SetScheduleReferenceChecker(workflowScheduleStore)
	runtimeSettings, err := workflowScheduleStore.GetSettings()
	if err != nil {
		logger.Error("could not load workflow automation settings", "error", err)
		os.Exit(1)
	}
	var backgroundMode atomic.Bool
	backgroundMode.Store(runtimeSettings.RuntimeMode == workflows.RuntimeModeBackground)
	workflowRunStore, err := workflows.OpenRunStore(filepath.Join(filepath.Dir(settingsPath), "workflow-runs.json"))
	if err != nil {
		logger.Error("could not open workflow run history", "error", err)
		_ = toolAudit.Close()
		_ = taskHistoryStore.Close()
		_ = conversationStore.Close()
		_ = usageLedger.Close()
		os.Exit(1)
	}
	agentRuntimeService := agentruntime.New(skillService, func(ctx context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool, onChunk func(string)) providerservice.ChatGenerationResult {
		return providerservice.GenerateChatStream(providerService, ctx, providerID, modelID, messages, consent, onChunk)
	}, func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	})
	agentProfileTaskService := agentruntime.NewProfileTaskService(profileStore, agentRuntimeService, taskHistoryStore)
	agentProfileTaskService.SetKnowledgeSearcher(knowledgeService)
	agentRuntimeService.SetToolRuntime(toolAuthorizationService, func(ctx context.Context, providerID, modelID string, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool) providerservice.ChatToolGenerationResult {
		return providerservice.GenerateChatWithTools(providerService, ctx, providerID, modelID, messages, tools, consent)
	})
	agentRuntimeService.SetAutomaticModelSelector(func(ctx context.Context, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool, pinnedProviderID, pinnedModelID string) providerservice.AutomaticModelSelectionResult {
		return providerservice.SelectAutomaticModel(providerService, ctx, "", messages, tools, consent, pinnedProviderID, pinnedModelID)
	})
	swarmPlanGenerator := swarm.PlanGenerator(func(ctx context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool) swarm.PlanGenerationResult {
		generated := providerService.GenerateChat(ctx, providerID, modelID, messages, consent)
		return swarm.PlanGenerationResult{
			Status: generated.Status, Message: generated.Message, Text: generated.Text,
			ProviderID: generated.ProviderID, ModelID: generated.ModelID,
		}
	})
	swarmService := swarm.NewService(swarmDefinitionStore, swarmRunStore, profileStore, agentProfileTaskService, taskHistoryStore, swarmPlanGenerator)
	workflowExecutionService := workflows.NewExecutionService(workflowStore, workflowRunStore, profileStore, agentProfileTaskService, taskHistoryStore)
	workflowSchedulerService := workflows.NewSchedulerService(workflowScheduleStore, workflowStore, workflowExecutionService)
	workflowSchedulerService.SetLifecycleMutex(workflowLifecycleMu)
	workflowSchedulerService.SetErrorHandler(func(err error) {
		logger.Error("workflow scheduler error", "error", err)
	})
	swarmService.SetProjectReferenceCleaner(projectService)
	projectService.SetExecutionReferenceValidators(
		func(taskID string) error { _, err := taskHistoryStore.Get(taskID); return err },
		func(runID string) error { _, err := swarmRunStore.Get(runID); return err },
	)
	projectService.SetExecutionReferenceCheckers(
		func(taskID string) (bool, error) {
			_, err := taskHistoryStore.Get(taskID)
			if errors.Is(err, agentruntime.ErrTaskHistoryNotFound) { return false, nil }
			return err == nil, err
		},
		func(runID string) (bool, error) {
			_, err := swarmRunStore.Get(runID)
			if errors.Is(err, swarm.ErrRunNotFound) { return false, nil }
			return err == nil, err
		},
	)
	removedTaskLinks, removedRunLinks, executionReconcileErr := projectService.ReconcileDanglingExecutionReferences()
	if executionReconcileErr != nil {
		logger.Error("could not reconcile stale Project execution references", "error", executionReconcileErr)
	} else if removedTaskLinks > 0 || removedRunLinks > 0 {
		logger.Info("reconciled stale Project execution references", "agent_tasks", removedTaskLinks, "swarm_runs", removedRunLinks)
	}

	chatService := chatservice.New(conversationStore, providerService, func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	})
	chatService.SetMediaAssetStore(mediaAssetStore)
	chatService.SetKnowledgeSearcher(knowledgeService)
	chatService.SetProjectReferenceCleaner(projectStore)
	chatService.SetLifecycleMutex(knowledgeLifecycleMu)

	app = application.New(application.Options{
		Name:        "Agent Hub",
		Description: "A unified workspace for models, agents, and tools.",
		Services: []application.Service{
			application.NewService(applicationService),
			application.NewService(skillService),
			application.NewService(credentialservice.New(credentials.NewSystemStore(), logger)),
			application.NewService(providerService),
			application.NewService(chatService),
			application.NewService(projectService),
			application.NewService(vaultService),
			application.NewService(knowledgeService),
			application.NewService(agentProfileService),
			application.NewService(agentProfileTaskService),
			application.NewService(taskHistoryService),
			application.NewService(toolAuthorizationService),
			application.NewService(integrationService),
			application.NewService(workflowService),
			application.NewService(workflowExecutionService),
			application.NewService(workflowSchedulerService),
			application.NewService(swarmService),
			application.NewService(updateService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	vaultService.SetApplication(app)
	updateService.SetApplication(app)

	toolAuthorizationService.SetEventEmitter(func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	})

	integrationService.SetEventEmitter(func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "Agent Hub",
		Width:            1360,
		Height:           900,
		MinWidth:         900,
		MinHeight:        640,
		BackgroundColour: application.NewRGB(12, 16, 17),
		URL:              "/",
	})

	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if backgroundMode.Load() {
			window.Hide()
			event.Cancel()
		}
	})

	systray := app.SystemTray.New()
	systray.SetIcon(trayIcon)
	systray.SetTooltip("Agent Hub")
	menu := app.NewMenu()
	menu.Add("Open Agent Hub").OnClick(func(_ *application.Context) {
		window.Show()
		window.Focus()
	})
	menu.AddSeparator()
	menu.Add("Quit Agent Hub").OnClick(func(_ *application.Context) {
		app.Quit()
	})
	systray.SetMenu(menu)
	systray.OnClick(func() {
		window.Show()
		window.Focus()
	})
	if backgroundMode.Load() {
		systray.Show()
	} else {
		systray.Hide()
	}
	workflowSchedulerService.SetRuntimeModeChanged(func(mode string) {
		enabled := mode == workflows.RuntimeModeBackground
		backgroundMode.Store(enabled)
		if enabled {
			systray.Show()
		} else {
			systray.Hide()
		}
	})

	window.Center()
	window.Show()

	logger.Info("starting Agent Hub", "version", appservice.ApplicationVersion, "log_path", logPath)
	if err := app.Run(); err != nil {
		logger.Error("application exited with an error", "error", err)
		_ = logFile.Close()
		os.Exit(1)
	}
}
