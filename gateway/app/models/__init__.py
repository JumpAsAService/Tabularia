"""Imports every model so `SQLModel.metadata` knows them at create_all()."""
from app.models.user import User, Group, UserGroupLink
from app.models.user_session import UserSession
from app.models.api_token import ApiToken
from app.models.webhook import Webhook, WebhookDelivery
from app.models.project import Project
from app.models.permission import Permission, Capability
from app.models.flow import Flow
from app.models.flow_version import FlowVersion
from app.models.flow_test import FlowTest
from app.models.git_settings import GitFollowFile, GitOutbox, GitReferenceMap, GitSettings
from app.models.connection import Connection
from app.models.datasource import Datasource
from app.models.run import Run
from app.models.upload import Upload
from app.models.blob_deletion import PendingBlobDeletion
from app.models.audit import AuditLog
from app.models.banner import Banner
from app.models.engine_policy import DisabledEngine
from app.models.engine_setting import EngineSetting
from app.models.worker_scaling import WorkerScaling
from app.models.siem import SiemDestination
from app.models.db_backup import DatabaseBackup
from app.models.gateway_setting import GatewaySetting, SettingsRollout
from app.models.scripting import (
    ScriptEnvironment, ScriptEnvironmentGroup, ScriptEnvironmentVariable, ScriptEnvironmentVersion, ScriptStorage,
)
from app.models.registry import ContainerRegistry, ContainerRegistryAccess, ContainerRegistryVariable
from app.models.saved_script import SavedScript, SavedScriptVersion
from app.models.saved_view import SavedView
from app.models.sql_script import SqlScript, SqlScriptVersion
from app.models.semantic_model import SemanticModel, SemanticModelVersion
from app.models.report import Report, ReportVersion, ReportView
from app.models.dashboard import Dashboard, DashboardVersion, DashboardView
from app.models.flow_group import FlowGroup
from app.models.notebook import Notebook, NotebookSession, NotebookTicket, NotebookVersion, NotebookVisitor
from app.models.notebook_read import NotebookRead
from app.models.ai_model import AiModel, AiPrompt, AiProvider
from app.models.ai_chat import AiChat, AiChatTurn, AiSpend
from app.models.ai_comment import AiComment, AiCommentThread
from app.models.agent import AgentDraft, AgentPlan
from app.models.privacy import PrivacyNotice
from app.models.shared_state import FlowPresence, LoginAttempt
from app.models.contract import DataContract, DataContractResult, DataContractVersion
from app.models.dbt_ai_text import DbtAiText
from app.models.share_link import ShareLink, ShareLinkSession, ShareLinkSettings
from app.models.data_api import DataApi, DataApiKey, DataApiPod, DataApiResource, DataApiStatus, DataApiUsage, DataApiVersion
from app.models.stream_consumer import StreamConsumer, StreamEvent, StreamOffset, StreamStatus
from app.models.trash import TrashItem, TrashRow
from app.models.home import UserFavourite, UserHome
from app.models.model_group import ModelGroup
from app.models.bayes_model import BayesModel, BayesModelVersion
from app.models.bayes_binary import BayesBinary, BayesSettings

__all__ = [
    "User", "Group", "UserGroupLink", "UserSession", "ApiToken", "Webhook", "WebhookDelivery", "Project", "Permission", "Capability",
    "Flow", "FlowVersion",
    "FlowTest", "GitSettings", "GitOutbox", "GitFollowFile", "GitReferenceMap", "Connection", "Datasource", "Run", "Upload", "PendingBlobDeletion",
    "AuditLog", "Banner", "DisabledEngine", "EngineSetting", "WorkerScaling", "SiemDestination", "DatabaseBackup", "GatewaySetting", "SettingsRollout", "ScriptStorage", "ScriptEnvironment", "ScriptEnvironmentVersion",
    "ScriptEnvironmentVariable", "ScriptEnvironmentGroup", "ContainerRegistry", "ContainerRegistryAccess",
    "ContainerRegistryVariable", "SavedScript", "SavedScriptVersion", "SavedView", "SqlScript", "SqlScriptVersion", "SemanticModel", "SemanticModelVersion", "Report", "ReportVersion", "ReportView", "Dashboard", "DashboardVersion", "DashboardView", "Notebook", "NotebookVersion", "NotebookSession", "NotebookVisitor", "NotebookTicket", "NotebookRead", "FlowGroup", "AiModel", "AiPrompt", "AiProvider", "AiChat", "AiChatTurn", "AiSpend", "AiComment", "AiCommentThread", "AgentDraft", "AgentPlan", "PrivacyNotice",
    "FlowPresence", "LoginAttempt",
    "DataContract", "DataContractResult", "DataContractVersion", "DbtAiText",
    "ShareLink", "ShareLinkSession", "ShareLinkSettings",
    "DataApi", "DataApiVersion", "DataApiResource", "DataApiKey", "DataApiUsage", "DataApiStatus", "DataApiPod",
    "StreamConsumer", "StreamEvent", "StreamOffset", "StreamStatus",
    "TrashItem", "TrashRow",
    "UserHome", "UserFavourite", "ModelGroup", "BayesModel", "BayesModelVersion",
    "BayesBinary", "BayesSettings",
]
