package projectservice

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/mediaasset"
	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
)

func TestProjectAssociationsRequireExistingSourcesAndPreserveThem(t *testing.T) {
	root := t.TempDir()
	conversations, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer conversations.Close()
	mediaAssets, err := mediaasset.Open(filepath.Join(root, "media"), 1024*1024)
	if err != nil { t.Fatal(err) }
	projects, err := projectstore.Open(filepath.Join(root, "projects.db"))
	if err != nil { t.Fatal(err) }
	defer projects.Close()

	conversation, err := conversations.SaveExchange("", "provider", "model", "question", "answer", 1, 1, time.Now())
	if err != nil { t.Fatal(err) }
	asset, err := mediaAssets.Import("sample.wav", "audio/wav", "audio", []byte("sample audio bytes"))
	if err != nil { t.Fatal(err) }
	service := New(projects, conversations, mediaAssets)
	project, err := service.CreateProject("Research", "References")
	if err != nil { t.Fatal(err) }

	if err := service.AddConversationToProject(project.ID, "missing-conversation"); err == nil { t.Fatal("expected unknown conversation to be rejected") }
	if err := service.AddMediaAssetToProject(project.ID, "missing-asset"); err == nil { t.Fatal("expected unknown media asset to be rejected") }
	if err := service.AddConversationToProject(project.ID, conversation.ID); err != nil { t.Fatal(err) }
	selectedContext, err := service.GetConversationProjectContext(conversation.ID)
	if err != nil { t.Fatal(err) }
	if selectedContext != project.ID { t.Fatalf("linking a conversation did not select its Project context: %q", selectedContext) }
	if err := service.AddMediaAssetToProject(project.ID, asset.ID); err != nil { t.Fatal(err) }

	associations, err := service.GetProjectAssociations(project.ID)
	if err != nil { t.Fatal(err) }
	if len(associations.ConversationIDs) != 1 || associations.ConversationIDs[0] != conversation.ID { t.Fatalf("unexpected conversation associations: %#v", associations) }
	if len(associations.MediaAssetIDs) != 1 || associations.MediaAssetIDs[0] != asset.ID { t.Fatalf("unexpected media associations: %#v", associations) }

	if _, err := service.ArchiveProject(project.ID); err != nil { t.Fatal(err) }
	if err := service.AddConversationToProject(project.ID, conversation.ID); err == nil { t.Fatal("expected archived project to reject new associations") }
	if err := service.DeleteProject(project.ID); err != nil { t.Fatal(err) }
	if _, err := conversations.Get(conversation.ID); err != nil { t.Fatalf("project deletion removed its conversation: %v", err) }
	if _, _, err := mediaAssets.Read(asset.ID); err != nil { t.Fatalf("project deletion removed its media asset: %v", err) }
}

func TestConversationProjectContextRequiresExistingConversationAndActiveProject(t *testing.T) {
	root := t.TempDir()
	conversations, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer conversations.Close()
	mediaAssets, err := mediaasset.Open(filepath.Join(root, "media"), 1024*1024)
	if err != nil { t.Fatal(err) }
	projects, err := projectstore.Open(filepath.Join(root, "projects.db"))
	if err != nil { t.Fatal(err) }
	defer projects.Close()

	service := New(projects, conversations, mediaAssets)
	first, err := service.CreateProject("First", "")
	if err != nil { t.Fatal(err) }
	second, err := service.CreateProject("Second", "")
	if err != nil { t.Fatal(err) }
	if err := service.SetConversationProjectContext(first.ID, "missing"); err == nil { t.Fatal("expected missing conversation to be rejected") }

	conversation, err := conversations.SaveExchange("", "provider", "model", "question", "answer", 1, 1, time.Now())
	if err != nil { t.Fatal(err) }
	if err := service.SetConversationProjectContext(first.ID, conversation.ID); err != nil { t.Fatal(err) }
	if err := service.SetConversationProjectContext(second.ID, conversation.ID); err != nil { t.Fatal(err) }
	selected, err := service.GetConversationProjectContext(conversation.ID)
	if err != nil { t.Fatal(err) }
	if selected != second.ID { t.Fatalf("selected context = %q, want %q", selected, second.ID) }

	if _, err := service.ArchiveProject(second.ID); err != nil { t.Fatal(err) }
	selected, err = service.GetConversationProjectContext(conversation.ID)
	if err != nil { t.Fatal(err) }
	if selected != "" { t.Fatalf("archived Project remains selected: %q", selected) }
	if err := service.SetConversationProjectContext(second.ID, conversation.ID); err == nil { t.Fatal("expected archived Project to be rejected") }
	if err := service.SetConversationProjectContext("", conversation.ID); err != nil { t.Fatal(err) }
}

func TestReconcileDanglingProjectReferences(t *testing.T) {
	root := t.TempDir()
	conversations, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer conversations.Close()
	mediaAssets, err := mediaasset.Open(filepath.Join(root, "media"), 1024*1024)
	if err != nil { t.Fatal(err) }
	projects, err := projectstore.Open(filepath.Join(root, "projects.db"))
	if err != nil { t.Fatal(err) }
	defer projects.Close()

	conversation, err := conversations.SaveExchange("", "provider", "model", "question", "answer", 1, 1, time.Now())
	if err != nil { t.Fatal(err) }
	asset, err := mediaAssets.Import("sample.wav", "audio/wav", "audio", []byte("sample audio"))
	if err != nil { t.Fatal(err) }
	project, err := projects.Create("Cleanup", "")
	if err != nil { t.Fatal(err) }
	if err := projects.AddConversation(project.ID, conversation.ID); err != nil { t.Fatal(err) }
	if err := projects.SetConversationProjectContext(project.ID, conversation.ID); err != nil { t.Fatal(err) }
	if err := projects.AddConversation(project.ID, "missing-conversation"); err != nil { t.Fatal(err) }
	if err := projects.AddMediaAsset(project.ID, asset.ID); err != nil { t.Fatal(err) }
	if err := projects.AddMediaAsset(project.ID, "missing-asset"); err != nil { t.Fatal(err) }

	if err := conversations.Delete(conversation.ID); err != nil { t.Fatal(err) }
	if err := mediaAssets.Delete(asset.ID); err != nil { t.Fatal(err) }

	service := New(projects, conversations, mediaAssets)
	removedConversations, removedAssets, err := service.ReconcileDanglingReferences()
	if err != nil { t.Fatal(err) }
	if removedConversations != 2 || removedAssets != 1 {
		t.Fatalf("removed references = (%d, %d), want (2, 1)", removedConversations, removedAssets)
	}
	associations, err := projects.Associations(project.ID)
	if err != nil { t.Fatal(err) }
	if len(associations.ConversationIDs) != 0 || len(associations.MediaAssetIDs) != 0 {
		t.Fatalf("dangling Project references remain: %#v", associations)
	}
	selected, err := projects.ConversationProjectContext(conversation.ID)
	if err != nil { t.Fatal(err) }
	if selected != "" { t.Fatalf("deleted conversation retained active Project context %q", selected) }

	removedConversations, removedAssets, err = service.ReconcileDanglingReferences()
	if err != nil { t.Fatal(err) }
	if removedConversations != 0 || removedAssets != 0 {
		t.Fatalf("second reconciliation was not idempotent: (%d, %d)", removedConversations, removedAssets)
	}
}
