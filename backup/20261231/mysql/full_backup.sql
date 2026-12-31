-- MySQL dump 10.13  Distrib 8.0.46, for Linux (aarch64)
--
-- Host: localhost    Database: platform_iam
-- ------------------------------------------------------
-- Server version	8.0.46

/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */;
/*!40101 SET @OLD_CHARACTER_SET_RESULTS=@@CHARACTER_SET_RESULTS */;
/*!40101 SET @OLD_COLLATION_CONNECTION=@@COLLATION_CONNECTION */;
/*!50503 SET NAMES utf8mb4 */;
/*!40103 SET @OLD_TIME_ZONE=@@TIME_ZONE */;
/*!40103 SET TIME_ZONE='+00:00' */;
/*!40014 SET @OLD_UNIQUE_CHECKS=@@UNIQUE_CHECKS, UNIQUE_CHECKS=0 */;
/*!40014 SET @OLD_FOREIGN_KEY_CHECKS=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;
/*!40101 SET @OLD_SQL_MODE=@@SQL_MODE, SQL_MODE='NO_AUTO_VALUE_ON_ZERO' */;
/*!40111 SET @OLD_SQL_NOTES=@@SQL_NOTES, SQL_NOTES=0 */;

--
-- Current Database: `platform_iam`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `platform_iam` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `platform_iam`;

--
-- Table structure for table `iam_data_scope`
--

DROP TABLE IF EXISTS `iam_data_scope`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_data_scope` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `role_id` bigint unsigned NOT NULL,
  `scope_type` varchar(20) NOT NULL COMMENT 'SELF/DEPT/DEPT_AND_SUB/ALL/CUSTOM',
  `org_ids` json DEFAULT NULL COMMENT 'CUSTOM 时的组织集合',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_role` (`role_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='数据权限范围';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_data_scope`
--

LOCK TABLES `iam_data_scope` WRITE;
/*!40000 ALTER TABLE `iam_data_scope` DISABLE KEYS */;
INSERT INTO `iam_data_scope` VALUES (1,1,1,'ALL',NULL,'2026-12-15 16:13:15.419'),(261756738212990976,1,261756737969721344,'DEPT_AND_SUB','[]','2026-12-24 15:27:49.594');
/*!40000 ALTER TABLE `iam_data_scope` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_org`
--

DROP TABLE IF EXISTS `iam_org`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_org` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `parent_id` bigint unsigned NOT NULL DEFAULT '0' COMMENT '父组织，0为根',
  `code` varchar(64) NOT NULL COMMENT '组织编码',
  `name` varchar(128) NOT NULL COMMENT '组织名称',
  `org_type` varchar(16) NOT NULL COMMENT 'GROUP/COMPANY/DEPT/TEAM',
  `path` varchar(512) NOT NULL COMMENT '路径快照 /1/12/135/',
  `level` int NOT NULL DEFAULT '1',
  `leader_user_id` bigint unsigned DEFAULT NULL COMMENT '负责人',
  `cost_center` varchar(64) DEFAULT NULL COMMENT '成本中心编码',
  `sort_no` int NOT NULL DEFAULT '0',
  `status` tinyint NOT NULL DEFAULT '1' COMMENT '1启用 0停用',
  `created_by` bigint unsigned DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_code` (`tenant_id`,`code`),
  KEY `idx_parent` (`tenant_id`,`parent_id`),
  KEY `idx_path` (`path`(255))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='组织';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_org`
--

LOCK TABLES `iam_org` WRITE;
/*!40000 ALTER TABLE `iam_org` DISABLE KEYS */;
INSERT INTO `iam_org` VALUES (1,1,0,'HQ','集团总部','COMPANY','/',1,NULL,'CC-HQ',1,1,NULL,'2026-12-15 16:13:15.412','2026-12-15 16:16:45.562',0),(2,1,1,'RD','研发中心','DEPT','/1',2,NULL,'CC-RD',1,1,1,'2026-12-15 16:13:15.413','2026-12-15 16:16:45.563',0),(3,1,1,'FIN','财务部','DEPT','/1',2,NULL,'CC-FIN',2,1,1,'2026-12-15 16:13:15.413','2026-12-15 16:16:45.564',0);
/*!40000 ALTER TABLE `iam_org` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_org_closure`
--

DROP TABLE IF EXISTS `iam_org_closure`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_org_closure` (
  `ancestor_id` bigint unsigned NOT NULL,
  `descendant_id` bigint unsigned NOT NULL,
  `depth` int NOT NULL DEFAULT '0' COMMENT '0表示自身',
  PRIMARY KEY (`ancestor_id`,`descendant_id`),
  KEY `idx_descendant` (`descendant_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='组织闭包表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_org_closure`
--

LOCK TABLES `iam_org_closure` WRITE;
/*!40000 ALTER TABLE `iam_org_closure` DISABLE KEYS */;
INSERT INTO `iam_org_closure` VALUES (1,1,0),(1,2,1),(1,3,1),(2,2,0),(3,3,0);
/*!40000 ALTER TABLE `iam_org_closure` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_permission`
--

DROP TABLE IF EXISTS `iam_permission`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_permission` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `parent_id` bigint unsigned NOT NULL DEFAULT '0',
  `perm_type` varchar(16) NOT NULL COMMENT 'MENU/BUTTON/API',
  `code` varchar(128) NOT NULL COMMENT '系统:模块:操作',
  `name` varchar(64) NOT NULL,
  `path` varchar(255) DEFAULT NULL COMMENT '前端路由',
  `http_method` varchar(16) DEFAULT NULL,
  `sort_no` int NOT NULL DEFAULT '0',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`tenant_id`,`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='权限项';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_permission`
--

LOCK TABLES `iam_permission` WRITE;
/*!40000 ALTER TABLE `iam_permission` DISABLE KEYS */;
INSERT INTO `iam_permission` VALUES (1001,1,0,'MENU','iam:user:list','用户列表','/api/v1/iam/users','GET',10,'2026-12-15 16:13:15.415'),(1002,1,1001,'API','iam:user:create','创建用户','/api/v1/iam/users','POST',11,'2026-12-15 16:13:15.415'),(1003,1,1001,'API','iam:user:update','修改用户','/api/v1/iam/users/{id}','PUT',12,'2026-12-15 16:13:15.415'),(1004,1,1001,'API','iam:user:status','启停用户','/api/v1/iam/users/{id}/status','POST',13,'2026-12-15 16:13:15.415'),(1005,1,1001,'API','iam:user:role:assign','分配用户角色','/api/v1/iam/users/{id}/roles','PUT',14,'2026-12-15 16:13:15.415'),(1006,1,0,'MENU','iam:org:list','组织列表','/api/v1/iam/orgs/tree','GET',20,'2026-12-15 16:13:15.415'),(1007,1,1006,'API','iam:org:create','创建组织','/api/v1/iam/orgs','POST',21,'2026-12-15 16:13:15.415'),(1008,1,1006,'API','iam:org:update','修改组织','/api/v1/iam/orgs/{id}','PUT',22,'2026-12-15 16:13:15.415'),(1009,1,1006,'API','iam:org:delete','删除组织','/api/v1/iam/orgs/{id}','DELETE',23,'2026-12-15 16:13:15.415'),(1010,1,1006,'API','iam:org:move','移动组织','/api/v1/iam/orgs/{id}/move','POST',24,'2026-12-15 16:13:15.415'),(1011,1,0,'MENU','iam:role:list','角色列表','/api/v1/iam/roles','GET',30,'2026-12-15 16:13:15.415'),(1012,1,1011,'API','iam:role:create','创建角色','/api/v1/iam/roles','POST',31,'2026-12-15 16:13:15.415'),(1013,1,1011,'API','iam:role:update','修改角色','/api/v1/iam/roles/{id}','PUT',32,'2026-12-15 16:13:15.415'),(1014,1,1011,'API','iam:role:delete','删除角色','/api/v1/iam/roles/{id}','DELETE',33,'2026-12-15 16:13:15.415'),(1015,1,1011,'API','iam:role:permission:bind','绑定角色权限','/api/v1/iam/roles/{id}/permissions','PUT',34,'2026-12-15 16:13:15.415'),(1016,1,1011,'API','iam:role:datascope:set','配置数据权限','/api/v1/iam/roles/{id}/data-scope','PUT',35,'2026-12-15 16:13:15.415'),(1017,1,0,'MENU','iam:permission:list','权限点列表','/api/v1/iam/permissions','GET',40,'2026-12-15 16:13:15.415'),(1018,1,0,'API','iam:me:read','查看当前用户','/api/v1/iam/me','GET',41,'2026-12-15 16:13:15.415'),(1101,1,0,'MENU','workflow:process:list','流程列表','/api/v1/workflow/processes','GET',50,'2026-12-15 16:13:15.415'),(1102,1,0,'MENU','oa:doc:list','公文列表','/api/v1/oa/docs','GET',60,'2026-12-15 16:13:15.415'),(1103,1,0,'MENU','finance:voucher:list','凭证列表','/api/v1/finance/vouchers','GET',70,'2026-12-15 16:13:15.415'),(1104,1,0,'MENU','operation:contract:list','合同列表','/api/v1/operation/contracts','GET',80,'2026-12-15 16:13:15.415'),(1105,1,0,'MENU','bi:report:view','报表查看','/api/v1/bi/reports','GET',90,'2026-12-15 16:13:15.415'),(1106,1,0,'MENU','etl:job:list','任务列表','/api/v1/etl/jobs','GET',100,'2026-12-15 16:13:15.415'),(1107,1,0,'MENU','notify:message:list','消息列表','/api/v1/notify/messages','GET',110,'2026-12-15 16:13:15.415'),(1108,1,0,'MENU','file:object:list','文件列表','/api/v1/file/objects','GET',120,'2026-12-15 16:13:15.415'),(1109,1,0,'MENU','basedata:dict:list','字典列表','/api/v1/basedata/dicts','GET',130,'2026-12-15 16:13:15.415');
/*!40000 ALTER TABLE `iam_permission` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_role`
--

DROP TABLE IF EXISTS `iam_role`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_role` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `code` varchar(64) NOT NULL,
  `name` varchar(64) NOT NULL,
  `role_scope` varchar(16) NOT NULL DEFAULT 'ORG' COMMENT 'PLATFORM全局/ORG组织级',
  `remark` varchar(255) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_code` (`tenant_id`,`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='角色';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_role`
--

LOCK TABLES `iam_role` WRITE;
/*!40000 ALTER TABLE `iam_role` DISABLE KEYS */;
INSERT INTO `iam_role` VALUES (1,1,'super_admin','超级管理员','tenant','内置超管角色，拥有全部权限码','2026-12-15 16:13:15.416','2026-12-15 16:16:45.565',0),(261756737969721344,1,'dept_mgr','部门经理','TENANT','数据权限测试','2026-12-24 15:27:49.540','2026-12-24 15:27:49.540',0);
/*!40000 ALTER TABLE `iam_role` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_role_permission`
--

DROP TABLE IF EXISTS `iam_role_permission`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_role_permission` (
  `role_id` bigint unsigned NOT NULL,
  `permission_id` bigint unsigned NOT NULL,
  PRIMARY KEY (`role_id`,`permission_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='角色权限';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_role_permission`
--

LOCK TABLES `iam_role_permission` WRITE;
/*!40000 ALTER TABLE `iam_role_permission` DISABLE KEYS */;
INSERT INTO `iam_role_permission` VALUES (1,1001),(1,1002),(1,1003),(1,1004),(1,1005),(1,1006),(1,1007),(1,1008),(1,1009),(1,1010),(1,1011),(1,1012),(1,1013),(1,1014),(1,1015),(1,1016),(1,1017),(1,1018),(1,1101),(1,1102),(1,1103),(1,1104),(1,1105),(1,1106),(1,1107),(1,1108),(1,1109);
/*!40000 ALTER TABLE `iam_role_permission` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_sso_client`
--

DROP TABLE IF EXISTS `iam_sso_client`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_sso_client` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `client_id` varchar(64) NOT NULL COMMENT '各子系统标识，如 oa/finance',
  `client_secret` varchar(128) NOT NULL,
  `name` varchar(64) NOT NULL,
  `redirect_uri` varchar(255) NOT NULL,
  `scope` varchar(255) DEFAULT NULL,
  `status` tinyint NOT NULL DEFAULT '1',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_client` (`client_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='OIDC 客户端（各子系统）';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_sso_client`
--

LOCK TABLES `iam_sso_client` WRITE;
/*!40000 ALTER TABLE `iam_sso_client` DISABLE KEYS */;
/*!40000 ALTER TABLE `iam_sso_client` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_tenant`
--

DROP TABLE IF EXISTS `iam_tenant`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_tenant` (
  `id` bigint unsigned NOT NULL COMMENT '租户ID',
  `code` varchar(64) NOT NULL COMMENT '租户编码',
  `name` varchar(128) NOT NULL COMMENT '租户名称',
  `status` tinyint NOT NULL DEFAULT '1' COMMENT '1启用 0停用',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='租户';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_tenant`
--

LOCK TABLES `iam_tenant` WRITE;
/*!40000 ALTER TABLE `iam_tenant` DISABLE KEYS */;
INSERT INTO `iam_tenant` VALUES (1,'platform','一体化平台',1,'2026-12-15 16:13:15.410','2026-12-15 16:16:45.561');
/*!40000 ALTER TABLE `iam_tenant` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_user`
--

DROP TABLE IF EXISTS `iam_user`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_user` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `username` varchar(64) NOT NULL,
  `password_hash` varchar(128) NOT NULL COMMENT 'bcrypt',
  `real_name` varchar(64) NOT NULL,
  `employee_no` varchar(64) DEFAULT NULL,
  `phone` varchar(32) DEFAULT NULL,
  `email` varchar(128) DEFAULT NULL,
  `primary_org_id` bigint unsigned NOT NULL COMMENT '主组织',
  `token_version` int NOT NULL DEFAULT '0' COMMENT '变更后旧token失效',
  `status` tinyint NOT NULL DEFAULT '1' COMMENT '1启用 0停用 2锁定',
  `last_login_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_username` (`tenant_id`,`username`),
  KEY `idx_primary_org` (`primary_org_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_user`
--

LOCK TABLES `iam_user` WRITE;
/*!40000 ALTER TABLE `iam_user` DISABLE KEYS */;
INSERT INTO `iam_user` VALUES (1,1,'admin','$2a$10$TIhIdT.zT6TL/LTXVvRWGeFnBxp/YuNzeOGURDfhbmGwHodhB0TIm','超级管理员','E0001',NULL,'admin@example.com',1,6,1,'2026-12-31 15:36:59.551','2026-12-15 16:13:15.417','2026-12-31 15:36:59.551',0),(2,1,'approver1','$2a$10$TIhIdT.zT6TL/LTXVvRWGeFnBxp/YuNzeOGURDfhbmGwHodhB0TIm','approver1',NULL,NULL,NULL,1,1,1,'2026-12-23 18:28:14.344','2026-12-23 14:58:18.911','2026-12-23 18:28:14.344',0),(3,1,'approver2','$2a$10$TIhIdT.zT6TL/LTXVvRWGeFnBxp/YuNzeOGURDfhbmGwHodhB0TIm','approver2',NULL,NULL,NULL,1,1,1,'2026-12-23 18:28:14.401','2026-12-23 14:58:18.912','2026-12-23 18:28:14.401',0),(261756738468843520,1,'deptuser','$2a$10$Kf3DSKT/tKbSPQ1v8YpNbeSLLHqjhQ5sgy9L7g9fEOJGslYfi1Cfi','部门用户',NULL,NULL,NULL,3,1,1,'2026-12-24 16:57:11.081','2026-12-24 15:27:49.655','2026-12-24 16:57:11.082',0);
/*!40000 ALTER TABLE `iam_user` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_user_org`
--

DROP TABLE IF EXISTS `iam_user_org`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_user_org` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `is_primary` tinyint NOT NULL DEFAULT '0',
  `position_name` varchar(64) DEFAULT NULL COMMENT '岗位',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_org` (`user_id`,`org_id`),
  KEY `idx_org` (`org_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户-组织多归属';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_user_org`
--

LOCK TABLES `iam_user_org` WRITE;
/*!40000 ALTER TABLE `iam_user_org` DISABLE KEYS */;
INSERT INTO `iam_user_org` VALUES (0,0,2,1,0,NULL,'2026-12-23 14:58:18.912'),(1,1,1,1,1,'平台管理员','2026-12-15 16:13:15.418'),(261756738477232128,1,261756738468843520,3,1,NULL,'2026-12-24 15:27:49.658');
/*!40000 ALTER TABLE `iam_user_org` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `iam_user_role`
--

DROP TABLE IF EXISTS `iam_user_role`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `iam_user_role` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `role_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL COMMENT '角色授予的组织范围',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_role_org` (`user_id`,`role_id`,`org_id`),
  KEY `idx_role` (`role_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户角色（按组织授予）';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `iam_user_role`
--

LOCK TABLES `iam_user_role` WRITE;
/*!40000 ALTER TABLE `iam_user_role` DISABLE KEYS */;
INSERT INTO `iam_user_role` VALUES (0,0,2,1,0,'2026-12-23 14:58:18.911'),(1,1,1,1,0,'2026-12-15 16:13:15.418'),(261756738489815040,1,261756738468843520,261756737969721344,3,'2026-12-24 15:27:49.660');
/*!40000 ALTER TABLE `iam_user_role` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'platform_iam'
--

--
-- Dumping routines for database 'platform_iam'
--

--
-- Current Database: `platform_wf`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `platform_wf` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `platform_wf`;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`),
  KEY `idx_topic` (`topic`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
INSERT INTO `sys_outbox` VALUES (262485350323073025,1,'wf-finished-262482944902311936','platform.wf.process.finished.v1','wf.process.finished','{\"bizId\": \"EX20261226-000002\", \"result\": \"APPROVED\", \"bizType\": \"fin_expense\", \"endTime\": \"2026-12-26T15:43:04+08:00\", \"procKey\": \"fin_expense\", \"tenantId\": 1, \"processInstanceId\": 262482944902311936}','SENT',0,NULL,'2026-12-26 15:43:04.260','2026-12-26 15:43:05.642'),(262490455860588544,1,'wf-task-created-262490455856394243-1','platform.wf.task.created.v1','wf.task.created','{\"bizId\": \"OA20261226-000006\", \"taskId\": 262490455856394243, \"bizType\": \"oa_leave\", \"nodeKey\": \"dept\", \"procKey\": \"oa_leave\", \"bizTitle\": \"PERSONAL 2026-12-28 请假\", \"nodeName\": \"部门审批\", \"tenantId\": 1, \"assigneeId\": 1, \"createTime\": \"2026-12-26T16:03:21+08:00\", \"initiatorId\": 1, \"processName\": \"请假审批流程\", \"processInstanceId\": 262490455848005632}','SENT',0,NULL,'2026-12-26 16:03:21.514','2026-12-26 16:03:21.651'),(264286934606557185,1,'wf-finished-262490455848005632','platform.workflow.process.completed.v1','workflow.process.completed','{\"bizId\": \"OA20261226-000006\", \"result\": \"APPROVED\", \"bizType\": \"oa_leave\", \"endTime\": \"2026-12-31T15:01:55+08:00\", \"procKey\": \"oa_leave\", \"tenantId\": 1, \"processInstanceId\": 262490455848005632}','SENT',0,NULL,'2026-12-31 15:01:55.424','2026-12-31 15:01:55.971');
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_form_def`
--

DROP TABLE IF EXISTS `wf_form_def`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_form_def` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `code` varchar(64) NOT NULL,
  `name` varchar(128) NOT NULL,
  `schema_json` json NOT NULL COMMENT 'JSON Schema 表单定义',
  `version` int NOT NULL DEFAULT '1',
  `status` varchar(16) NOT NULL DEFAULT 'DRAFT',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code_ver` (`tenant_id`,`code`,`version`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程表单定义';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_form_def`
--

LOCK TABLES `wf_form_def` WRITE;
/*!40000 ALTER TABLE `wf_form_def` DISABLE KEYS */;
INSERT INTO `wf_form_def` VALUES (261387024781545472,1,'leave_form','请假申请单','{\"type\": \"object\", \"required\": [\"days\", \"amount\", \"reason\"], \"properties\": {\"days\": {\"type\": \"integer\", \"title\": \"天数\", \"minimum\": 1}, \"amount\": {\"type\": \"number\", \"title\": \"金额\", \"minimum\": 0}, \"reason\": {\"type\": \"string\", \"title\": \"事由\", \"minLength\": 2}}}',1,'PUBLISHED','2026-12-23 14:58:43.049'),(261390570721644544,1,'str_form','字符串表单','{\"type\": \"object\", \"required\": [\"f1\"], \"properties\": {\"f1\": {\"type\": \"string\"}}}',1,'PUBLISHED','2026-12-23 15:12:48.465');
/*!40000 ALTER TABLE `wf_form_def` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_cc`
--

DROP TABLE IF EXISTS `wf_process_cc`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_cc` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `inst_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `read_flag` tinyint NOT NULL DEFAULT '0',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_user` (`tenant_id`,`user_id`,`read_flag`),
  KEY `idx_inst` (`inst_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='抄送';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_cc`
--

LOCK TABLES `wf_process_cc` WRITE;
/*!40000 ALTER TABLE `wf_process_cc` DISABLE KEYS */;
INSERT INTO `wf_process_cc` VALUES (261388173647548416,1,261388173513330688,3,0,'2026-12-23 15:03:16.955');
/*!40000 ALTER TABLE `wf_process_cc` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_def`
--

DROP TABLE IF EXISTS `wf_process_def`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_def` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `proc_key` varchar(64) NOT NULL COMMENT '流程标识，如 oa_leave',
  `name` varchar(128) NOT NULL,
  `version` int NOT NULL DEFAULT '1',
  `form_code` varchar(64) DEFAULT NULL,
  `owner_system` varchar(32) NOT NULL COMMENT '归属系统 oa/finance',
  `status` varchar(16) NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/PUBLISHED/OFFLINE',
  `remark` varchar(255) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_key_ver` (`tenant_id`,`proc_key`,`version`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程定义';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_def`
--

LOCK TABLES `wf_process_def` WRITE;
/*!40000 ALTER TABLE `wf_process_def` DISABLE KEYS */;
INSERT INTO `wf_process_def` VALUES (261362471044911104,1,'leave_demo','请假审批（演示）',1,NULL,'oa','PUBLISHED','首刀验收用例','2026-12-23 13:21:08.978','2026-12-23 13:21:09.042'),(261362729816690688,1,'leave_two_step','两级审批（演示）',1,NULL,'oa','PUBLISHED',NULL,'2026-12-23 13:22:10.674','2026-12-23 13:22:10.769'),(261387024827682816,1,'leave_e2e','请假审批E2E',1,'leave_form','workflow','PUBLISHED',NULL,'2026-12-23 14:58:43.056','2026-12-23 14:58:43.074'),(261390570771976192,1,'neg_0','负向',1,'leave_form','workflow','DRAFT',NULL,'2026-12-23 15:12:48.474','2026-12-23 15:12:48.474'),(261390570855862272,1,'pos_cond','正向',1,'leave_form','workflow','DRAFT',NULL,'2026-12-23 15:12:48.495','2026-12-23 15:12:48.495'),(261392272526938112,1,'multi_branch','多分支请假',1,'leave_form','workflow','PUBLISHED',NULL,'2026-12-23 15:19:34.204','2026-12-23 18:28:14.412'),(261689451665690624,1,'oa_doc','公文审批流程',1,NULL,'oa','PUBLISHED','��发起→部门审批→结束','2026-12-24 11:00:27.232','2026-12-24 11:00:45.653'),(261689451825074176,1,'oa_leave','请假审批流程',1,NULL,'oa','PUBLISHED','��发起→部门审批→结束','2026-12-24 11:00:27.271','2026-12-24 11:00:45.674'),(261737671401934848,1,'fin_expense','费用报销审批',1,NULL,'finance','PUBLISHED','finance 验收用单级审批','2026-12-24 14:12:03.713','2026-12-24 14:12:03.728'),(261737671485820928,1,'fin_payment','付款审批',1,NULL,'finance','PUBLISHED','finance 验收用单级审批','2026-12-24 14:12:03.733','2026-12-24 14:12:03.744'),(261754547389599744,1,'op_contract','合同审批',1,NULL,'operation','OFFLINE','operation 合同提交审批','2026-12-24 15:19:07.263','2026-12-24 15:23:14.646'),(261755585052020736,1,'op_contract','合同审批',2,NULL,'operation','PUBLISHED','operation 合同提交审批','2026-12-24 15:23:14.661','2026-12-24 15:23:14.724');
/*!40000 ALTER TABLE `wf_process_def` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_edge`
--

DROP TABLE IF EXISTS `wf_process_edge`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_edge` (
  `id` bigint unsigned NOT NULL,
  `def_id` bigint unsigned NOT NULL,
  `source_key` varchar(64) NOT NULL,
  `target_key` varchar(64) NOT NULL,
  `condition_expr` varchar(512) DEFAULT NULL COMMENT 'expr 表达式',
  `priority` int NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  KEY `idx_def` (`def_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程连线';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_edge`
--

LOCK TABLES `wf_process_edge` WRITE;
/*!40000 ALTER TABLE `wf_process_edge` DISABLE KEYS */;
INSERT INTO `wf_process_edge` VALUES (261362471065882624,261362471044911104,'start','mgr',NULL,0),(261362471065882625,261362471044911104,'mgr','end',NULL,0),(261387024852848640,261387024827682816,'start','n1',NULL,1),(261387024857042944,261387024827682816,'n1','cc1','amount >= 5000',1),(261387024857042945,261387024827682816,'n1','n3',NULL,9),(261387024861237248,261387024827682816,'cc1','n2',NULL,1),(261387024865431552,261387024827682816,'n2','n3',NULL,1),(261387024865431553,261387024827682816,'n3','end',NULL,1),(261390570788753408,261390570771976192,'start','n1',NULL,1),(261390570788753409,261390570771976192,'n1','end','len(reason) > 2',1),(261390570792947712,261390570771976192,'n1','end',NULL,9),(261390570872639488,261390570855862272,'start','n1',NULL,1),(261390570876833792,261390570855862272,'n1','end','amount >= 5000 && reason != \"\"',1),(261390570881028096,261390570855862272,'n1','end',NULL,9),(261392272556298240,261392272526938112,'start','n1',NULL,1),(261392272556298241,261392272526938112,'n1','big','amount >= 5000',1),(261392272560492544,261392272526938112,'n1','small','amount >= 1000',2),(261392272564686848,261392272526938112,'n1','end',NULL,9),(261392272564686849,261392272526938112,'big','end',NULL,1),(261392272568881152,261392272526938112,'small','end',NULL,1),(261689451686662144,261689451665690624,'start','dept',NULL,1),(261689451690856448,261689451665690624,'dept','end',NULL,1),(261689451837657088,261689451825074176,'start','dept',NULL,1),(261689451841851392,261689451825074176,'dept','end',NULL,1),(261737671422906368,261737671401934848,'start','n1',NULL,1),(261737671427100672,261737671401934848,'n1','end',NULL,1),(261737671494209537,261737671485820928,'start','n1',NULL,1),(261737671498403840,261737671485820928,'n1','end',NULL,1),(261754547414765568,261754547389599744,'start','n1',NULL,1),(261754547418959872,261754547389599744,'n1','end',NULL,1),(261755585068797952,261755585052020736,'start','n1',NULL,1),(261755585072992256,261755585052020736,'n1','end',NULL,1);
/*!40000 ALTER TABLE `wf_process_edge` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_inst`
--

DROP TABLE IF EXISTS `wf_process_inst`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_inst` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `proc_key` varchar(64) NOT NULL,
  `def_id` bigint unsigned NOT NULL,
  `def_version` int NOT NULL,
  `biz_type` varchar(32) NOT NULL COMMENT 'OA_LEAVE/FIN_EXPENSE',
  `business_key` varchar(64) NOT NULL COMMENT '业务单号',
  `biz_title` varchar(255) DEFAULT NULL,
  `initiator_id` bigint unsigned NOT NULL,
  `initiator_org_path` varchar(512) DEFAULT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'RUNNING' COMMENT 'RUNNING/APPROVED/REJECTED/TERMINATED/WITHDRAWN',
  `current_node_key` varchar(64) DEFAULT NULL,
  `form_data` json DEFAULT NULL COMMENT '表单快照',
  `origin_inst_id` bigint unsigned DEFAULT NULL COMMENT '驳回重提来源实例ID',
  `start_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `end_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_biz` (`tenant_id`,`biz_type`,`business_key`),
  KEY `idx_initiator` (`tenant_id`,`initiator_id`,`status`),
  KEY `idx_status` (`status`,`start_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程实例';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_inst`
--

LOCK TABLES `wf_process_inst` WRITE;
/*!40000 ALTER TABLE `wf_process_inst` DISABLE KEYS */;
INSERT INTO `wf_process_inst` VALUES (262482944902311936,1,1,'/','fin_expense',261737671401934848,1,'fin_expense','EX20261226-000002','报销单 EX20261226-000002',1,'/','APPROVED',NULL,'{\"bill_no\": \"EX20261226-000002\", \"currency\": \"CNY\", \"budget_id\": 261737973496680448, \"applicant_id\": 1, \"expense_type\": \"TRAVEL\", \"total_amount\": \"1.00\"}',NULL,'2026-12-26 15:33:30.762','2026-12-26 15:43:04.259','2026-12-26 15:43:04.259'),(262490455848005632,1,1,'/','oa_leave',261689451825074176,1,'oa_leave','OA20261226-000006','PERSONAL 2026-12-28 请假',1,'/','APPROVED',NULL,'{\"days\": 1, \"reason\": \"演示：验证待办消息链路\", \"bill_no\": \"OA20261226-000006\", \"end_time\": \"2026-12-28T18:00:00+08:00\", \"leave_type\": \"PERSONAL\", \"start_time\": \"2026-12-28T09:00:00+08:00\"}',NULL,'2026-12-26 16:03:21.512','2026-12-31 15:01:55.424','2026-12-31 15:01:55.424');
/*!40000 ALTER TABLE `wf_process_inst` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_node`
--

DROP TABLE IF EXISTS `wf_process_node`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_node` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `def_id` bigint unsigned NOT NULL,
  `node_key` varchar(64) NOT NULL,
  `node_name` varchar(128) NOT NULL,
  `node_type` varchar(20) NOT NULL COMMENT 'START/APPROVAL/CC/CONDITION/PARALLEL/PARALLEL_JOIN/SERVICE/TIMEOUT/END',
  `multi_mode` varchar(8) DEFAULT NULL COMMENT 'ANY或签/ALL会签/SEQ依次',
  `assignee_type` varchar(32) DEFAULT NULL COMMENT 'USER/USER_LIST/ORG_LEADER/UP_LEVEL/ROLE_IN_ORG/ROLE_IN_SCOPE/INITIATOR_LEADER',
  `assignee_value` json DEFAULT NULL,
  `timeout_hours` int DEFAULT NULL,
  `timeout_action` varchar(20) DEFAULT NULL COMMENT 'REMIND/AUTO_PASS/AUTO_REJECT',
  `service_topic` varchar(128) DEFAULT NULL COMMENT 'SERVICE节点事件主题',
  `allow_reject` tinyint NOT NULL DEFAULT '1',
  `sort_no` int NOT NULL DEFAULT '0',
  `position_x` int NOT NULL DEFAULT '0' COMMENT 'ç”»å¸ƒXåæ ‡',
  `position_y` int NOT NULL DEFAULT '0' COMMENT 'ç”»å¸ƒYåæ ‡',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_def_node` (`def_id`,`node_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程节点';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_node`
--

LOCK TABLES `wf_process_node` WRITE;
/*!40000 ALTER TABLE `wf_process_node` DISABLE KEYS */;
INSERT INTO `wf_process_node` VALUES (261362471049105408,1,261362471044911104,'start','发起','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261362471057494016,1,261362471044911104,'mgr','主管审批','APPROVAL','ANY','USER','\"1\"',NULL,NULL,NULL,1,1,0,0),(261362471061688320,1,261362471044911104,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,2,0,0),(261362729820884992,1,261362729816690688,'start','发起','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261362729825079296,1,261362729816690688,'mgr1','一级主管','APPROVAL','ANY','USER','\"1\"',NULL,NULL,NULL,1,1,0,0),(261362729829273600,1,261362729816690688,'mgr2','二级主管','APPROVAL','ANY','USER','\"1\"',NULL,NULL,NULL,1,2,0,0),(261362729833467904,1,261362729816690688,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,3,0,0),(261387024831877120,1,261387024827682816,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,1,0,0),(261387024836071424,1,261387024827682816,'n1','直属主管审批','APPROVAL','ANY','USER','1',NULL,NULL,NULL,1,2,0,0),(261387024840265728,1,261387024827682816,'cc1','抄送财务','CC',NULL,'USER','3',NULL,NULL,NULL,1,3,0,0),(261387024844460032,1,261387024827682816,'n2','财务复核','APPROVAL','ANY','USER','2',NULL,NULL,NULL,1,4,0,0),(261387024848654336,1,261387024827682816,'n3','总经理审批','APPROVAL','ANY','USER','3',NULL,NULL,NULL,0,5,0,0),(261387024848654337,1,261387024827682816,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,6,0,0),(261390570776170496,1,261390570771976192,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261390570780364800,1,261390570771976192,'n1','主管','APPROVAL','ANY','USER','1',NULL,NULL,NULL,1,1,0,0),(261390570784559104,1,261390570771976192,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,2,0,0),(261390570860056576,1,261390570855862272,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261390570864250880,1,261390570855862272,'n1','主管','APPROVAL','ANY','USER','1',NULL,NULL,NULL,1,1,0,0),(261390570868445184,1,261390570855862272,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,2,0,0),(261392272531132416,1,261392272526938112,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261392272535326720,1,261392272526938112,'n1','主管审批','APPROVAL','ANY','USER','1',NULL,NULL,NULL,1,1,0,0),(261392272539521024,1,261392272526938112,'big','总监审批','APPROVAL','ANY','USER','2',NULL,NULL,NULL,1,2,0,0),(261392272547909632,1,261392272526938112,'small','人事审批','APPROVAL','ANY','USER','3',NULL,NULL,NULL,1,3,0,0),(261392272547909633,1,261392272526938112,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,4,0,0),(261689451674079232,1,261689451665690624,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261689451678273536,1,261689451665690624,'dept','部门审批','APPROVAL','ANY','USER','[\"1\"]',NULL,NULL,NULL,1,1,0,0),(261689451682467840,1,261689451665690624,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,2,0,0),(261689451829268480,1,261689451825074176,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,10,0,0),(261689451833462784,1,261689451825074176,'dept','部门审批','APPROVAL','ANY','USER','[\"1\"]',NULL,NULL,NULL,1,1,0,0),(261689451833462785,1,261689451825074176,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,2,0,0),(261737671410323456,1,261737671401934848,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,1,0,0),(261737671414517760,1,261737671401934848,'n1','财务审批','APPROVAL','ANY','USER','\"1\"',NULL,NULL,NULL,1,2,0,0),(261737671418712064,1,261737671401934848,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,3,0,0),(261737671485820929,1,261737671485820928,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,1,0,0),(261737671490015232,1,261737671485820928,'n1','财务审批','APPROVAL','ANY','USER','\"1\"',NULL,NULL,NULL,1,2,0,0),(261737671494209536,1,261737671485820928,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,3,0,0),(261754547393794048,1,261754547389599744,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,1,0,0),(261754547402182656,1,261754547389599744,'n1','合同审批','APPROVAL','ANY','USER','{\"ids\": [1]}',NULL,NULL,NULL,1,2,0,0),(261754547406376960,1,261754547389599744,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,3,0,0),(261755585056215040,1,261755585052020736,'start','开始','START',NULL,NULL,NULL,NULL,NULL,NULL,1,1,0,0),(261755585060409344,1,261755585052020736,'n1','合同审批','APPROVAL','ANY','USER','[1]',NULL,NULL,NULL,1,2,0,0),(261755585064603648,1,261755585052020736,'end','结束','END',NULL,NULL,NULL,NULL,NULL,NULL,1,3,0,0);
/*!40000 ALTER TABLE `wf_process_node` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_record`
--

DROP TABLE IF EXISTS `wf_process_record`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_record` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `inst_id` bigint unsigned NOT NULL,
  `node_key` varchar(64) NOT NULL,
  `node_name` varchar(128) NOT NULL,
  `task_id` bigint unsigned DEFAULT NULL,
  `operator_id` bigint unsigned DEFAULT NULL,
  `action` varchar(20) NOT NULL,
  `opinion` varchar(1000) DEFAULT NULL,
  `attachments` json DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`,`create_time`),
  KEY `idx_inst` (`inst_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='审批记录'
/*!50100 PARTITION BY RANGE (to_days(`create_time`))
(PARTITION p202612 VALUES LESS THAN (740347) ENGINE = InnoDB,
 PARTITION p202701 VALUES LESS THAN (740378) ENGINE = InnoDB,
 PARTITION p202702 VALUES LESS THAN (740406) ENGINE = InnoDB,
 PARTITION pmax VALUES LESS THAN MAXVALUE ENGINE = InnoDB) */;
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_record`
--

LOCK TABLES `wf_process_record` WRITE;
/*!40000 ALTER TABLE `wf_process_record` DISABLE KEYS */;
INSERT INTO `wf_process_record` VALUES (262482944902311937,1,262482944902311936,'','',NULL,1,'START','发起流程',NULL,'2026-12-26 15:33:30.763'),(262482944906506244,1,262482944902311936,'start','开始',NULL,1,'AUTO_PASS','自动通过：START',NULL,'2026-12-26 15:33:30.764'),(262485350310490112,1,262482944902311936,'n1','财务审批',262482944910700544,1,'APPROVE','同意',NULL,'2026-12-26 15:43:04.257'),(262485350323073024,1,262482944902311936,'end','结束',NULL,1,'END','流程结束：APPROVED',NULL,'2026-12-26 15:43:04.259'),(262490455848005633,1,262490455848005632,'','',NULL,1,'START','发起流程',NULL,'2026-12-26 16:03:21.512'),(262490455856394242,1,262490455848005632,'start','开始',NULL,1,'AUTO_PASS','自动通过：START',NULL,'2026-12-26 16:03:21.514'),(264286934589779968,1,262490455848005632,'dept','部门审批',262490455856394243,1,'APPROVE','kafka topic rename e2e',NULL,'2026-12-31 15:01:55.421'),(264286934606557184,1,262490455848005632,'end','结束',NULL,1,'END','流程结束：APPROVED',NULL,'2026-12-31 15:01:55.424');
/*!40000 ALTER TABLE `wf_process_record` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_task`
--

DROP TABLE IF EXISTS `wf_process_task`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_task` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `inst_id` bigint unsigned NOT NULL,
  `node_key` varchar(64) NOT NULL,
  `node_name` varchar(128) NOT NULL,
  `assignee_id` bigint unsigned NOT NULL,
  `assignee_org_id` bigint unsigned DEFAULT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/DONE/CANCELED/TRANSFERRED',
  `multi_mode` varchar(8) DEFAULT NULL,
  `action` varchar(20) DEFAULT NULL COMMENT 'APPROVE/REJECT/TRANSFER/ADD_SIGN',
  `opinion` varchar(1000) DEFAULT NULL,
  `attachments` json DEFAULT NULL,
  `deadline` datetime(3) DEFAULT NULL COMMENT '超时时间',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `finish_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_assignee_pending` (`tenant_id`,`assignee_id`,`status`),
  KEY `idx_inst` (`inst_id`),
  KEY `idx_deadline` (`status`,`deadline`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程任务/待办';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_task`
--

LOCK TABLES `wf_process_task` WRITE;
/*!40000 ALTER TABLE `wf_process_task` DISABLE KEYS */;
INSERT INTO `wf_process_task` VALUES (262482944910700544,1,262482944902311936,'n1','财务审批',1,NULL,'APPROVED','ANY','APPROVE','同意',NULL,NULL,'2026-12-26 15:33:30.764','2026-12-26 15:43:04.256'),(262490455856394243,1,262490455848005632,'dept','部门审批',1,NULL,'APPROVED','ANY','APPROVE','kafka topic rename e2e',NULL,NULL,'2026-12-26 16:03:21.514','2026-12-31 15:01:55.420');
/*!40000 ALTER TABLE `wf_process_task` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `wf_process_var`
--

DROP TABLE IF EXISTS `wf_process_var`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `wf_process_var` (
  `id` bigint unsigned NOT NULL,
  `inst_id` bigint unsigned NOT NULL,
  `var_key` varchar(64) NOT NULL,
  `var_value` json NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_inst_var` (`inst_id`,`var_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='流程变量';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `wf_process_var`
--

LOCK TABLES `wf_process_var` WRITE;
/*!40000 ALTER TABLE `wf_process_var` DISABLE KEYS */;
INSERT INTO `wf_process_var` VALUES (262482944902311938,262482944902311936,'bill_no','\"EX20261226-000002\"'),(262482944902311939,262482944902311936,'budget_id','261737973496680448'),(262482944906506240,262482944902311936,'currency','\"CNY\"'),(262482944906506241,262482944902311936,'expense_type','\"TRAVEL\"'),(262482944906506242,262482944902311936,'total_amount','\"1.00\"'),(262482944906506243,262482944902311936,'applicant_id','1'),(262490455852199936,262490455848005632,'bill_no','\"OA20261226-000006\"'),(262490455852199937,262490455848005632,'days','1'),(262490455852199938,262490455848005632,'end_time','\"2026-12-28T18:00:00+08:00\"'),(262490455852199939,262490455848005632,'leave_type','\"PERSONAL\"'),(262490455856394240,262490455848005632,'reason','\"演示：验证待办消息链路\"'),(262490455856394241,262490455848005632,'start_time','\"2026-12-28T09:00:00+08:00\"');
/*!40000 ALTER TABLE `wf_process_var` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'platform_wf'
--

--
-- Dumping routines for database 'platform_wf'
--

--
-- Current Database: `biz_oa`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `biz_oa` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `biz_oa`;

--
-- Table structure for table `oa_document`
--

DROP TABLE IF EXISTS `oa_document`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `oa_document` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `doc_no` varchar(64) NOT NULL,
  `doc_type` varchar(20) NOT NULL COMMENT 'IN收文/OUT发文/REPORT签报',
  `title` varchar(255) NOT NULL,
  `content` mediumtext,
  `urgency` varchar(16) NOT NULL DEFAULT 'NORMAL',
  `status` varchar(20) NOT NULL DEFAULT 'DRAFT',
  `process_inst_id` bigint unsigned DEFAULT NULL,
  `created_by` bigint unsigned NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_doc_no` (`tenant_id`,`doc_no`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='公文';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `oa_document`
--

LOCK TABLES `oa_document` WRITE;
/*!40000 ALTER TABLE `oa_document` DISABLE KEYS */;
/*!40000 ALTER TABLE `oa_document` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `oa_leave`
--

DROP TABLE IF EXISTS `oa_leave`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `oa_leave` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `bill_no` varchar(64) NOT NULL,
  `applicant_id` bigint unsigned NOT NULL,
  `leave_type` varchar(32) NOT NULL COMMENT '事假/年假/病假/调休',
  `start_time` datetime(3) NOT NULL,
  `end_time` datetime(3) NOT NULL,
  `days` decimal(6,2) NOT NULL,
  `reason` varchar(500) DEFAULT NULL,
  `status` varchar(20) NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/RUNNING/APPROVED/REJECTED/WITHDRAWN',
  `process_inst_id` bigint unsigned DEFAULT NULL,
  `approve_time` datetime(3) DEFAULT NULL,
  `created_by` bigint unsigned NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_bill_no` (`tenant_id`,`bill_no`),
  KEY `idx_applicant` (`tenant_id`,`applicant_id`,`status`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='请假单';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `oa_leave`
--

LOCK TABLES `oa_leave` WRITE;
/*!40000 ALTER TABLE `oa_leave` DISABLE KEYS */;
INSERT INTO `oa_leave` VALUES (262490455705403392,1,1,'/','OA20261226-000006',1,'PERSONAL','2026-12-28 09:00:00.000','2026-12-28 18:00:00.000',1.00,'演示：验证待办消息链路','APPROVED',262490455848005632,'2026-12-31 15:01:55.000',1,'2026-12-26 16:03:21.478','2026-12-31 15:01:55.978',0);
/*!40000 ALTER TABLE `oa_leave` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
INSERT INTO `sys_idempotent` VALUES (262485356132188160,'platform.wf.process.finished.v1:wf-finished-262482944902311936','oa_consume','2026-12-26 15:43:05.645'),(264286936934400000,'platform.workflow.process.completed.v1:wf-finished-262490455848005632','oa_consume','2026-12-31 15:01:55.979');
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'biz_oa'
--

--
-- Dumping routines for database 'biz_oa'
--

--
-- Current Database: `biz_finance`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `biz_finance` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `biz_finance`;

--
-- Table structure for table `fin_account`
--

DROP TABLE IF EXISTS `fin_account`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_account` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `code` varchar(32) NOT NULL COMMENT '科目编码',
  `name` varchar(128) NOT NULL,
  `parent_id` bigint unsigned NOT NULL DEFAULT '0',
  `level` int NOT NULL DEFAULT '1',
  `direction` varchar(8) NOT NULL COMMENT 'DEBIT借/CREDIT贷',
  `is_leaf` tinyint NOT NULL DEFAULT '1' COMMENT '仅叶子可记账',
  `status` tinyint NOT NULL DEFAULT '1',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`tenant_id`,`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='会计科目';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_account`
--

LOCK TABLES `fin_account` WRITE;
/*!40000 ALTER TABLE `fin_account` DISABLE KEYS */;
INSERT INTO `fin_account` VALUES (261736920915120128,1,'1001','银行存款',0,1,'DEBIT',0,1,'2026-12-24 14:09:04.786'),(261736920952868864,1,'2241','其他应付款',0,1,'CREDIT',0,1,'2026-12-24 14:09:04.792'),(261736920973840384,1,'2221','应交税费',0,1,'CREDIT',0,1,'2026-12-24 14:09:04.796'),(261736920986423296,1,'6602','管理费用',0,1,'DEBIT',0,1,'2026-12-24 14:09:04.800'),(261736921007394816,1,'1403','原材料',0,1,'DEBIT',0,1,'2026-12-24 14:09:04.805'),(261736921028366336,1,'100201','银行存款-基本户',261736920915120128,2,'DEBIT',1,1,'2026-12-24 14:09:04.809'),(261736921049337856,1,'224101','其他应付款-个人',261736920952868864,2,'CREDIT',1,1,'2026-12-24 14:09:04.814'),(261736921070309376,1,'222101','应交税费-进项税额',261736920973840384,2,'CREDIT',1,1,'2026-12-24 14:09:04.820'),(261736921091280896,1,'660201','管理费用-差旅费',261736920986423296,2,'DEBIT',1,1,'2026-12-24 14:09:04.824'),(261736921112252416,1,'660202','管理费用-办公费',261736920986423296,2,'DEBIT',1,1,'2026-12-24 14:09:04.830'),(261736921133223936,1,'660203','管理费用-办公用品',261736920986423296,2,'DEBIT',1,1,'2026-12-24 14:09:04.835'),(261736921154195456,1,'660204','管理费用-业务招待费',261736920986423296,2,'DEBIT',1,1,'2026-12-24 14:09:04.839'),(261736921179361280,1,'660299','管理费用-其他',261736920986423296,2,'DEBIT',1,1,'2026-12-24 14:09:04.845'),(261736921200332800,1,'140301','原材料-采购',261736921007394816,2,'DEBIT',1,1,'2026-12-24 14:09:04.850');
/*!40000 ALTER TABLE `fin_account` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_budget`
--

DROP TABLE IF EXISTS `fin_budget`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_budget` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `year` smallint NOT NULL,
  `subject_code` varchar(32) NOT NULL COMMENT '预算科目/费用类型',
  `total_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `used_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `frozen_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `version` int NOT NULL DEFAULT '0' COMMENT '乐观锁',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_budget` (`tenant_id`,`org_id`,`year`,`subject_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='年度预算';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_budget`
--

LOCK TABLES `fin_budget` WRITE;
/*!40000 ALTER TABLE `fin_budget` DISABLE KEYS */;
INSERT INTO `fin_budget` VALUES (261737973496680448,1,1,'/',2026,'660201',8000.00,1.00,0.00,7,'2026-12-24 14:13:15.739','2026-12-26 15:43:05.646'),(261737973681229824,1,1,'/',2026,'660202',100.00,0.00,0.00,1,'2026-12-24 14:13:15.782','2026-12-24 14:13:15.782');
/*!40000 ALTER TABLE `fin_budget` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_budget_exec`
--

DROP TABLE IF EXISTS `fin_budget_exec`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_budget_exec` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `budget_id` bigint unsigned NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `biz_id` varchar(64) NOT NULL,
  `amount` decimal(18,2) NOT NULL,
  `exec_type` varchar(16) NOT NULL COMMENT 'OCCUPY占用/RELEASE释放/ACTUAL实际',
  `exec_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_biz_exec` (`biz_type`,`biz_id`,`exec_type`),
  KEY `idx_budget` (`budget_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='预算执行流水';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_budget_exec`
--

LOCK TABLES `fin_budget_exec` WRITE;
/*!40000 ALTER TABLE `fin_budget_exec` DISABLE KEYS */;
INSERT INTO `fin_budget_exec` VALUES (262482944868765696,1,261737973496680448,'EXPENSE','EX20261226-000002',1.00,'FREEZE','2026-12-26 15:33:30.754'),(262485356140580864,1,261737973496680448,'fin_expense','EX20261226-000002',1.00,'CONSUME','2026-12-26 15:43:05.646');
/*!40000 ALTER TABLE `fin_budget_exec` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_expense`
--

DROP TABLE IF EXISTS `fin_expense`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_expense` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `bill_no` varchar(64) NOT NULL,
  `applicant_id` bigint unsigned NOT NULL,
  `expense_type` varchar(32) NOT NULL COMMENT 'TRAVEL/DAILY/PURCHASE/ENTERTAIN',
  `total_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `currency` varchar(8) NOT NULL DEFAULT 'CNY',
  `status` varchar(20) NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/RUNNING/APPROVED/REJECTED/PAID/ARCHIVED',
  `process_inst_id` bigint unsigned DEFAULT NULL,
  `budget_id` bigint unsigned DEFAULT NULL,
  `voucher_id` bigint unsigned DEFAULT NULL,
  `approve_time` datetime(3) DEFAULT NULL,
  `created_by` bigint unsigned NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_bill_no` (`tenant_id`,`bill_no`),
  KEY `idx_applicant` (`tenant_id`,`applicant_id`,`status`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='报销单';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_expense`
--

LOCK TABLES `fin_expense` WRITE;
/*!40000 ALTER TABLE `fin_expense` DISABLE KEYS */;
INSERT INTO `fin_expense` VALUES (262482944864571392,1,1,'/','EX20261226-000002',1,'TRAVEL',1.00,'CNY','APPROVED',262482944902311936,261737973496680448,NULL,'2026-12-26 15:43:04.000',1,'2026-12-26 15:33:30.753','2026-12-26 15:43:05.646',0);
/*!40000 ALTER TABLE `fin_expense` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_expense_item`
--

DROP TABLE IF EXISTS `fin_expense_item`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_expense_item` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `expense_id` bigint unsigned NOT NULL,
  `fee_type` varchar(32) NOT NULL COMMENT '费用类型，映射科目',
  `amount` decimal(18,2) NOT NULL,
  `tax_rate` decimal(6,4) NOT NULL DEFAULT '0.0000',
  `tax_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `invoice_id` bigint unsigned DEFAULT NULL,
  `occur_date` date DEFAULT NULL,
  `remark` varchar(255) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_expense` (`expense_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='报销明细';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_expense_item`
--

LOCK TABLES `fin_expense_item` WRITE;
/*!40000 ALTER TABLE `fin_expense_item` DISABLE KEYS */;
INSERT INTO `fin_expense_item` VALUES (262482944864571393,1,262482944864571392,'OTHER',1.00,0.0000,0.00,NULL,'2026-12-26',NULL);
/*!40000 ALTER TABLE `fin_expense_item` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_invoice`
--

DROP TABLE IF EXISTS `fin_invoice`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_invoice` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `invoice_type` varchar(16) NOT NULL COMMENT 'VAT_SPECIAL/VAT_NORMAL/ELECTRONIC',
  `invoice_code` varchar(32) DEFAULT NULL,
  `invoice_no` varchar(64) NOT NULL,
  `amount` decimal(18,2) NOT NULL COMMENT '价税合计',
  `tax_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `issue_date` date NOT NULL,
  `seller_name` varchar(255) DEFAULT NULL,
  `file_id` bigint unsigned DEFAULT NULL,
  `verify_status` varchar(16) NOT NULL DEFAULT 'NONE' COMMENT 'NONE/PASSED/FAILED',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_invoice_no` (`tenant_id`,`invoice_no`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='发票';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_invoice`
--

LOCK TABLES `fin_invoice` WRITE;
/*!40000 ALTER TABLE `fin_invoice` DISABLE KEYS */;
/*!40000 ALTER TABLE `fin_invoice` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_payment`
--

DROP TABLE IF EXISTS `fin_payment`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_payment` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `pay_no` varchar(64) NOT NULL,
  `biz_type` varchar(32) NOT NULL COMMENT 'EXPENSE/CONTRACT/OTHER',
  `biz_id` varchar(64) NOT NULL,
  `payee_name` varchar(255) NOT NULL,
  `payee_account` varchar(64) DEFAULT NULL,
  `amount` decimal(18,2) NOT NULL,
  `status` varchar(20) NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/APPROVED/PAID/FAILED',
  `pay_date` date DEFAULT NULL,
  `process_inst_id` bigint unsigned DEFAULT NULL,
  `voucher_id` bigint unsigned DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_pay_no` (`tenant_id`,`pay_no`),
  KEY `idx_biz` (`biz_type`,`biz_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='付款单';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_payment`
--

LOCK TABLES `fin_payment` WRITE;
/*!40000 ALTER TABLE `fin_payment` DISABLE KEYS */;
/*!40000 ALTER TABLE `fin_payment` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_period`
--

DROP TABLE IF EXISTS `fin_period`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_period` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `year` smallint NOT NULL,
  `month` tinyint NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'OPEN' COMMENT 'OPEN/CLOSED',
  `close_time` datetime(3) DEFAULT NULL,
  `close_by` bigint unsigned DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_period` (`tenant_id`,`year`,`month`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='会计期间';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_period`
--

LOCK TABLES `fin_period` WRITE;
/*!40000 ALTER TABLE `fin_period` DISABLE KEYS */;
INSERT INTO `fin_period` VALUES (261736921229692928,1,2026,1,'OPEN',NULL,NULL),(261736921233887232,1,2026,2,'OPEN',NULL,NULL),(261736921242275840,1,2026,3,'OPEN',NULL,NULL),(261736921246470144,1,2026,4,'OPEN',NULL,NULL),(261736921246470145,1,2026,5,'OPEN',NULL,NULL),(261736921250664448,1,2026,6,'OPEN',NULL,NULL),(261736921254858752,1,2026,7,'OPEN',NULL,NULL),(261736921259053056,1,2026,8,'OPEN',NULL,NULL),(261736921263247360,1,2026,9,'OPEN',NULL,NULL),(261736921263247361,1,2026,10,'OPEN',NULL,NULL),(261736921271635968,1,2026,11,'OPEN',NULL,NULL),(261736921275830272,1,2026,12,'OPEN',NULL,NULL);
/*!40000 ALTER TABLE `fin_period` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_voucher`
--

DROP TABLE IF EXISTS `fin_voucher`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_voucher` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `year` smallint NOT NULL,
  `month` tinyint NOT NULL,
  `voucher_no` varchar(32) NOT NULL COMMENT '期间内顺序号',
  `biz_type` varchar(32) NOT NULL COMMENT 'EXPENSE/PAYMENT/MANUAL',
  `biz_id` varchar(64) DEFAULT NULL,
  `summary` varchar(255) DEFAULT NULL,
  `total_debit` decimal(18,2) NOT NULL,
  `total_credit` decimal(18,2) NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/POSTED/REVERSED',
  `post_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_voucher_no` (`tenant_id`,`year`,`month`,`voucher_no`),
  KEY `idx_biz` (`biz_type`,`biz_id`),
  KEY `idx_period` (`tenant_id`,`year`,`month`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='记账凭证';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_voucher`
--

LOCK TABLES `fin_voucher` WRITE;
/*!40000 ALTER TABLE `fin_voucher` DISABLE KEYS */;
/*!40000 ALTER TABLE `fin_voucher` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `fin_voucher_entry`
--

DROP TABLE IF EXISTS `fin_voucher_entry`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `fin_voucher_entry` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `voucher_id` bigint unsigned NOT NULL,
  `line_no` int NOT NULL,
  `account_code` varchar(32) NOT NULL,
  `summary` varchar(255) DEFAULT NULL,
  `debit_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `credit_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `aux_json` json DEFAULT NULL COMMENT '辅助核算（部门/项目/人员）',
  PRIMARY KEY (`id`),
  KEY `idx_voucher` (`voucher_id`),
  KEY `idx_account` (`tenant_id`,`account_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='凭证分录';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `fin_voucher_entry`
--

LOCK TABLES `fin_voucher_entry` WRITE;
/*!40000 ALTER TABLE `fin_voucher_entry` DISABLE KEYS */;
/*!40000 ALTER TABLE `fin_voucher_entry` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
INSERT INTO `sys_idempotent` VALUES (262485356153163776,'platform.wf.process.finished.v1:wf-finished-262482944902311936','fin_consume','2026-12-26 15:43:05.649'),(264286936917626880,'platform.workflow.process.completed.v1:wf-finished-262490455848005632','fin_consume','2026-12-31 15:01:55.976');
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'biz_finance'
--

--
-- Dumping routines for database 'biz_finance'
--

--
-- Current Database: `biz_operation`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `biz_operation` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `biz_operation`;

--
-- Table structure for table `op_biz_data`
--

DROP TABLE IF EXISTS `op_biz_data`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `op_biz_data` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `metric_code` varchar(64) NOT NULL,
  `biz_date` date NOT NULL,
  `value` decimal(18,4) NOT NULL,
  `source` varchar(32) NOT NULL COMMENT 'MANUAL/IMPORT/EVENT',
  `dim_json` json DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_metric_date` (`tenant_id`,`metric_code`,`biz_date`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='业务量台账';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `op_biz_data`
--

LOCK TABLES `op_biz_data` WRITE;
/*!40000 ALTER TABLE `op_biz_data` DISABLE KEYS */;
/*!40000 ALTER TABLE `op_biz_data` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `op_contract`
--

DROP TABLE IF EXISTS `op_contract`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `op_contract` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `contract_no` varchar(64) NOT NULL,
  `name` varchar(255) NOT NULL,
  `contract_type` varchar(20) NOT NULL COMMENT 'SALE销售/PURCHASE采购/SERVICE服务',
  `party_name` varchar(255) NOT NULL COMMENT '对方单位',
  `amount` decimal(18,2) NOT NULL,
  `sign_date` date DEFAULT NULL,
  `owner_id` bigint unsigned DEFAULT NULL COMMENT '负责人',
  `status` varchar(20) NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/RUNNING/ACTIVE/COMPLETED/TERMINATED',
  `process_inst_id` bigint unsigned DEFAULT NULL,
  `received_amount` decimal(18,2) NOT NULL DEFAULT '0.00' COMMENT '已回款',
  `finance_sync_flag` tinyint NOT NULL DEFAULT '0' COMMENT '0未同步 1已同步 2同步失败',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_contract_no` (`tenant_id`,`contract_no`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='合同';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `op_contract`
--

LOCK TABLES `op_contract` WRITE;
/*!40000 ALTER TABLE `op_contract` DISABLE KEYS */;
/*!40000 ALTER TABLE `op_contract` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `op_project`
--

DROP TABLE IF EXISTS `op_project`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `op_project` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `org_path` varchar(512) NOT NULL,
  `project_no` varchar(64) NOT NULL,
  `name` varchar(255) NOT NULL,
  `manager_id` bigint unsigned DEFAULT NULL,
  `budget_amount` decimal(18,2) NOT NULL DEFAULT '0.00',
  `actual_cost` decimal(18,2) NOT NULL DEFAULT '0.00',
  `progress` decimal(5,2) NOT NULL DEFAULT '0.00',
  `start_date` date DEFAULT NULL,
  `end_date` date DEFAULT NULL,
  `status` varchar(20) NOT NULL DEFAULT 'DRAFT',
  `finance_sync_flag` tinyint NOT NULL DEFAULT '0',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted` tinyint NOT NULL DEFAULT '0',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_project_no` (`tenant_id`,`project_no`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='项目';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `op_project`
--

LOCK TABLES `op_project` WRITE;
/*!40000 ALTER TABLE `op_project` DISABLE KEYS */;
/*!40000 ALTER TABLE `op_project` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `op_target`
--

DROP TABLE IF EXISTS `op_target`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `op_target` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned NOT NULL,
  `year` smallint NOT NULL,
  `metric_code` varchar(64) NOT NULL COMMENT '关联 bi_metric_def',
  `target_value` decimal(18,4) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_target` (`tenant_id`,`org_id`,`year`,`metric_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='经营目标';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `op_target`
--

LOCK TABLES `op_target` WRITE;
/*!40000 ALTER TABLE `op_target` DISABLE KEYS */;
/*!40000 ALTER TABLE `op_target` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
INSERT INTO `sys_idempotent` VALUES (262485356136390656,'operation:wf-finished-262482944902311936','op_consume','2026-12-26 15:43:05.645'),(262485356148973568,'platform.wf.process.finished.v1:wf-finished-262482944902311936','op_consume','2026-12-26 15:43:05.648'),(264286958774149120,'operation:wf-finished-262490455848005632','op_consume','2026-12-31 15:02:01.186'),(264286958778343424,'platform.workflow.process.completed.v1:wf-finished-262490455848005632','op_consume','2026-12-31 15:02:01.187');
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'biz_operation'
--

--
-- Dumping routines for database 'biz_operation'
--

--
-- Current Database: `biz_bi`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `biz_bi` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `biz_bi`;

--
-- Table structure for table `bi_dashboard`
--

DROP TABLE IF EXISTS `bi_dashboard`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `bi_dashboard` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `code` varchar(64) NOT NULL,
  `name` varchar(128) NOT NULL,
  `board_type` varchar(16) NOT NULL COMMENT 'SCREEN大屏/DASH看板',
  `layout_json` json NOT NULL COMMENT '组件与图表配置',
  `data_scope` varchar(20) NOT NULL DEFAULT 'DEPT_AND_SUB',
  `status` tinyint NOT NULL DEFAULT '1',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`tenant_id`,`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='看板/大屏配置';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `bi_dashboard`
--

LOCK TABLES `bi_dashboard` WRITE;
/*!40000 ALTER TABLE `bi_dashboard` DISABLE KEYS */;
INSERT INTO `bi_dashboard` VALUES (261776204904796160,1,'BI_MAIN','经营总览看板','DASH','[{\"agg\": \"sum\", \"end\": \"2026-12-31\", \"key\": \"k1\", \"type\": \"card\", \"start\": \"2026-01-01\", \"title\": \"合同金额\", \"metric\": \"operation_contract_amount\", \"granularity\": \"month\"}, {\"agg\": \"sum\", \"end\": \"2026-12-31\", \"key\": \"k2\", \"type\": \"card\", \"start\": \"2026-12-01\", \"title\": \"报销金额\", \"metric\": \"finance_expense_amount\", \"granularity\": \"day\"}, {\"agg\": \"sum\", \"end\": \"2026-12-31\", \"key\": \"k3\", \"type\": \"line\", \"start\": \"2026-01-01\", \"title\": \"经营收入趋势\", \"metric\": \"REVENUE\", \"granularity\": \"month\"}, {\"agg\": \"sum\", \"end\": \"2026-12-31\", \"key\": \"k4\", \"type\": \"card\", \"start\": \"2026-01-01\", \"title\": \"付款金额\", \"metric\": \"finance_payment_amount\", \"granularity\": \"month\"}]','COMPANY',1,'2026-12-24 16:45:10.817');
/*!40000 ALTER TABLE `bi_dashboard` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `bi_metric_def`
--

DROP TABLE IF EXISTS `bi_metric_def`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `bi_metric_def` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `metric_code` varchar(64) NOT NULL,
  `name` varchar(128) NOT NULL,
  `domain` varchar(16) NOT NULL COMMENT 'OA/FIN/OP',
  `agg_type` varchar(16) NOT NULL COMMENT 'SUM/COUNT/AVG/RATE/EXPR',
  `formula` varchar(512) DEFAULT NULL COMMENT 'expr 计算公式',
  `unit` varchar(16) DEFAULT NULL,
  `caliber_desc` varchar(500) DEFAULT NULL COMMENT '口径说明（业务确认）',
  `dims` json DEFAULT NULL COMMENT '可用维度',
  `status` tinyint NOT NULL DEFAULT '1',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_metric` (`tenant_id`,`metric_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='指标定义（全平台唯一口径来源）';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `bi_metric_def`
--

LOCK TABLES `bi_metric_def` WRITE;
/*!40000 ALTER TABLE `bi_metric_def` DISABLE KEYS */;
INSERT INTO `bi_metric_def` VALUES (261776139523985408,1,'operation_contract_amount','合同金额','OP','SUM',NULL,'元','已审批合同金额合计（op_contract.status=APPROVED）','[\"org\", \"month\"]',1,'2026-12-24 16:44:55.229'),(261776139578511360,1,'finance_expense_amount','报销金额','FIN','SUM',NULL,'元','已审批报销单金额合计（fin_expense.status=APPROVED）','[\"org\", \"month\"]',1,'2026-12-24 16:44:55.242'),(261776139633037312,1,'finance_payment_amount','付款金额','FIN','SUM',NULL,'元','已付款单据金额合计（fin_payment.status=PAID）','[\"org\", \"month\"]',1,'2026-12-24 16:44:55.254'),(261776139683368960,1,'REVENUE','经营收入','OP','SUM',NULL,'元','经营数据指标 REVENUE 收入金额合计','[\"org\", \"month\"]',1,'2026-12-24 16:44:55.266');
/*!40000 ALTER TABLE `bi_metric_def` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `etl_job`
--

DROP TABLE IF EXISTS `etl_job`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `etl_job` (
  `id` bigint NOT NULL COMMENT 'é›ªèŠ±ä¸»é”®',
  `tenant_id` bigint NOT NULL COMMENT 'ç§Ÿæˆ·ID',
  `job_code` varchar(64) NOT NULL COMMENT 'ä»»åŠ¡ç¼–ç ï¼Œå†…ç½®ä»»åŠ¡å›ºå®šï¼šfinance.expense ç­‰',
  `name` varchar(128) NOT NULL COMMENT 'ä»»åŠ¡åç§°',
  `source_table` varchar(64) NOT NULL COMMENT 'æºè¡¨ï¼ˆåº“.è¡¨ï¼Œéœ€åœ¨å†…ç½®ç™½åå•å†…ï¼‰',
  `id_column` varchar(32) NOT NULL DEFAULT 'id' COMMENT 'å¢žé‡æ°´ä½åˆ—ï¼ˆè‡ªå¢žä¸»é”®ï¼‰',
  `value_column` varchar(32) NOT NULL COMMENT 'é‡‘é¢/æ•°å€¼åˆ—',
  `date_column` varchar(32) NOT NULL COMMENT 'ä¸šåŠ¡æ—¥æœŸåˆ—ï¼ˆè½ biz_dateï¼‰',
  `org_column` varchar(32) NOT NULL DEFAULT 'org_id' COMMENT 'ç»„ç»‡åˆ—ï¼ˆè½ org_idï¼‰',
  `status_column` varchar(32) DEFAULT NULL COMMENT 'çŠ¶æ€è¿‡æ»¤åˆ—ï¼Œç©ºè¡¨ç¤ºä¸è¿‡æ»¤',
  `status_value` varchar(32) DEFAULT NULL COMMENT 'çŠ¶æ€è¿‡æ»¤å–å€¼',
  `deleted_column` varchar(32) DEFAULT NULL COMMENT 'è½¯åˆ åˆ—ï¼Œéžç©ºæ—¶é™„åŠ  =0 æ¡ä»¶',
  `dim_column` varchar(32) DEFAULT NULL COMMENT 'ç»´åº¦åˆ—ï¼ˆé€ä¼ ä¸º dim_jsonï¼‰',
  `metric_column` varchar(32) DEFAULT NULL COMMENT 'æŒ‡æ ‡ç¼–ç åˆ—ï¼ˆéžç©ºæ—¶é€ä¼ æºè¡¨ metric_codeï¼‰',
  `metric_code` varchar(64) DEFAULT NULL COMMENT 'å›ºå®šæŒ‡æ ‡ç¼–ç ',
  `domain` varchar(16) NOT NULL DEFAULT 'OP' COMMENT 'ä¸šåŠ¡åŸŸï¼šOA/FIN/OP',
  `batch_size` int NOT NULL DEFAULT '1000' COMMENT 'å•æ‰¹è¯»å–è¡Œæ•°',
  `enabled` tinyint NOT NULL DEFAULT '1' COMMENT '1=å¯ç”¨ 0=åœç”¨',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT 'åˆ›å»ºæ—¶é—´',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT 'æ›´æ–°æ—¶é—´',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_job` (`tenant_id`,`job_code`),
  KEY `idx_enabled` (`tenant_id`,`enabled`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='ETL æŠ½å–ä»»åŠ¡å®šä¹‰';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `etl_job`
--

LOCK TABLES `etl_job` WRITE;
/*!40000 ALTER TABLE `etl_job` DISABLE KEYS */;
INSERT INTO `etl_job` VALUES (261775058760896512,1,'finance.expense','报销单金额抽取','biz_finance.fin_expense','id','total_amount','create_time','org_id','status','APPROVED','deleted',NULL,NULL,'finance_expense_amount','FIN',1000,1,'2026-12-24 16:40:37','2026-12-24 16:40:37'),(261775058773479424,1,'finance.payment','付款单金额抽取','biz_finance.fin_payment','id','amount','create_time','org_id','status','PAID',NULL,NULL,NULL,'finance_payment_amount','FIN',1000,1,'2026-12-24 16:40:37','2026-12-24 16:40:37'),(261775058781868032,1,'operation.contract','合同金额抽取','biz_operation.op_contract','id','amount','create_time','org_id','status','APPROVED','deleted',NULL,NULL,'operation_contract_amount','OP',1000,1,'2026-12-24 16:40:37','2026-12-24 16:40:37'),(261775058794450944,1,'operation.bizdata','经营数据抽取','biz_operation.op_biz_data','id','value','biz_date','org_id',NULL,NULL,NULL,'dim_json','metric_code',NULL,'OP',1000,1,'2026-12-24 16:40:37','2026-12-24 16:40:37'),(261779517180219392,1,'op.contract_received','合同回款金额','biz_operation.op_contract','id','received_amount','create_time','org_id','status','APPROVED','deleted',NULL,NULL,'operation_contract_received','OP',1000,1,'2026-12-24 16:58:20','2026-12-24 16:58:35');
/*!40000 ALTER TABLE `etl_job` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'biz_bi'
--

--
-- Dumping routines for database 'biz_bi'
--

--
-- Current Database: `platform_common`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `platform_common` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `platform_common`;

--
-- Table structure for table `sys_audit_log`
--

DROP TABLE IF EXISTS `sys_audit_log`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_audit_log` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned DEFAULT NULL,
  `user_id` bigint unsigned DEFAULT NULL,
  `module` varchar(32) NOT NULL,
  `action` varchar(64) NOT NULL,
  `biz_type` varchar(32) DEFAULT NULL,
  `biz_id` varchar(64) DEFAULT NULL,
  `detail` json DEFAULT NULL,
  `ip` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`,`create_time`),
  KEY `idx_user_time` (`user_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='审计日志'
/*!50100 PARTITION BY RANGE (to_days(`create_time`))
(PARTITION p202612 VALUES LESS THAN (740347) ENGINE = InnoDB,
 PARTITION p202701 VALUES LESS THAN (740378) ENGINE = InnoDB,
 PARTITION p202702 VALUES LESS THAN (740406) ENGINE = InnoDB,
 PARTITION pmax VALUES LESS THAN MAXVALUE ENGINE = InnoDB) */;
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_audit_log`
--

LOCK TABLES `sys_audit_log` WRITE;
/*!40000 ALTER TABLE `sys_audit_log` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_audit_log` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_dict`
--

DROP TABLE IF EXISTS `sys_dict`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_dict` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `dict_code` varchar(64) NOT NULL,
  `dict_name` varchar(64) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_dict` (`tenant_id`,`dict_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='数据字典';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_dict`
--

LOCK TABLES `sys_dict` WRITE;
/*!40000 ALTER TABLE `sys_dict` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_dict` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_dict_item`
--

DROP TABLE IF EXISTS `sys_dict_item`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_dict_item` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `dict_code` varchar(64) NOT NULL,
  `item_value` varchar(64) NOT NULL,
  `item_label` varchar(128) NOT NULL,
  `sort_no` int NOT NULL DEFAULT '0',
  `status` tinyint NOT NULL DEFAULT '1',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_item` (`tenant_id`,`dict_code`,`item_value`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='字典项';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_dict_item`
--

LOCK TABLES `sys_dict_item` WRITE;
/*!40000 ALTER TABLE `sys_dict_item` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_dict_item` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_file`
--

DROP TABLE IF EXISTS `sys_file`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_file` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `file_name` varchar(255) NOT NULL,
  `object_key` varchar(255) NOT NULL COMMENT 'MinIO 对象键',
  `file_size` bigint NOT NULL DEFAULT '0',
  `content_type` varchar(128) DEFAULT NULL,
  `md5` varchar(32) DEFAULT NULL,
  `biz_type` varchar(32) DEFAULT NULL,
  `biz_id` varchar(64) DEFAULT NULL,
  `created_by` bigint unsigned DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_biz` (`biz_type`,`biz_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='文件元数据';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_file`
--

LOCK TABLES `sys_file` WRITE;
/*!40000 ALTER TABLE `sys_file` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_file` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_serial`
--

DROP TABLE IF EXISTS `sys_serial`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_serial` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `prefix` varchar(16) NOT NULL,
  `date_part` varchar(16) NOT NULL COMMENT '如 20261204',
  `current_val` bigint NOT NULL DEFAULT '0',
  `step` int NOT NULL DEFAULT '100',
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_serial` (`tenant_id`,`biz_type`,`date_part`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='单号序列';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_serial`
--

LOCK TABLES `sys_serial` WRITE;
/*!40000 ALTER TABLE `sys_serial` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_serial` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'platform_common'
--

--
-- Dumping routines for database 'platform_common'
--

--
-- Current Database: `platform_base`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `platform_base` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `platform_base`;

--
-- Table structure for table `sys_audit_log`
--

DROP TABLE IF EXISTS `sys_audit_log`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_audit_log` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `org_id` bigint unsigned DEFAULT NULL,
  `user_id` bigint unsigned DEFAULT NULL,
  `module` varchar(32) NOT NULL,
  `action` varchar(64) NOT NULL,
  `biz_type` varchar(32) DEFAULT NULL,
  `biz_id` varchar(64) DEFAULT NULL,
  `detail` json DEFAULT NULL,
  `ip` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`,`create_time`),
  KEY `idx_user_time` (`user_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='审计日志'
/*!50100 PARTITION BY RANGE (to_days(`create_time`))
(PARTITION p202612 VALUES LESS THAN (740347) ENGINE = InnoDB,
 PARTITION p202701 VALUES LESS THAN (740378) ENGINE = InnoDB,
 PARTITION p202702 VALUES LESS THAN (740406) ENGINE = InnoDB,
 PARTITION pmax VALUES LESS THAN MAXVALUE ENGINE = InnoDB) */;
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_audit_log`
--

LOCK TABLES `sys_audit_log` WRITE;
/*!40000 ALTER TABLE `sys_audit_log` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_audit_log` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_dict`
--

DROP TABLE IF EXISTS `sys_dict`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_dict` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `dict_code` varchar(64) NOT NULL,
  `dict_name` varchar(64) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_dict` (`tenant_id`,`dict_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='数据字典';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_dict`
--

LOCK TABLES `sys_dict` WRITE;
/*!40000 ALTER TABLE `sys_dict` DISABLE KEYS */;
INSERT INTO `sys_dict` VALUES (261370105592549376,1,'demo_order_status','订单状态(演示)','2026-12-23 13:51:29.196'),(261792789979729920,1,'chain_test','联调字典','2026-12-24 17:51:05.006'),(261794051416657920,1,'chain_test2','联调字典2','2026-12-24 17:56:05.757');
/*!40000 ALTER TABLE `sys_dict` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_dict_item`
--

DROP TABLE IF EXISTS `sys_dict_item`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_dict_item` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `dict_code` varchar(64) NOT NULL,
  `item_value` varchar(64) NOT NULL,
  `item_label` varchar(128) NOT NULL,
  `sort_no` int NOT NULL DEFAULT '0',
  `status` tinyint NOT NULL DEFAULT '1',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_item` (`tenant_id`,`dict_code`,`item_value`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='字典项';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_dict_item`
--

LOCK TABLES `sys_dict_item` WRITE;
/*!40000 ALTER TABLE `sys_dict_item` DISABLE KEYS */;
INSERT INTO `sys_dict_item` VALUES (261370105772904448,1,'demo_order_status','1','待支付',20,1),(261370105819041792,1,'demo_order_status','2','已支付(改)',5,1),(261792790206222336,1,'chain_test','A','甲',1,1),(261794051638956032,1,'chain_test2','A','甲',1,1);
/*!40000 ALTER TABLE `sys_dict_item` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_serial`
--

DROP TABLE IF EXISTS `sys_serial`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_serial` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `prefix` varchar(16) NOT NULL,
  `date_part` varchar(16) NOT NULL COMMENT '如 20261204',
  `current_val` bigint NOT NULL DEFAULT '0',
  `step` int NOT NULL DEFAULT '100',
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_serial` (`tenant_id`,`biz_type`,`date_part`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='单号序列';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_serial`
--

LOCK TABLES `sys_serial` WRITE;
/*!40000 ALTER TABLE `sys_serial` DISABLE KEYS */;
INSERT INTO `sys_serial` VALUES (261370319095205888,1,'SO','ORD','20261223',8,100,'2026-12-23 13:52:20.148'),(261370319200063488,1,'PO','PO','20261223',1,100,'2026-12-23 13:52:20.123'),(261371552954585088,1,'MPP','MP','20261223',118,100,'2026-12-23 13:57:54.362'),(261372329508999168,1,'MQ','MQ','20261223',60,100,'2026-12-23 14:00:19.501'),(261372329936818176,1,'MR','MR','20261223',40,100,'2026-12-23 14:00:19.572'),(261690556734771200,1,'OA_DOC','OA','20261224',1,100,'2026-12-24 11:04:50.704'),(261737117762195456,1,'VOUCHER','VO','20261224',5,100,'2026-12-24 18:02:54.724'),(261737973618315264,1,'EXPENSE','EX','20261224',5,100,'2026-12-24 18:02:13.818'),(261741353883406336,1,'PAYMENT','PA','20261224',1,100,'2026-12-24 14:26:41.686'),(261754738784079872,1,'PRJ','PR','20261224',10,100,'2026-12-24 18:02:55.029'),(261755244550033408,1,'CONTRACT','CO','20261224',7,100,'2026-12-24 18:02:55.127'),(261792387708227584,1,'OA_LEAVE','OA','20261224',6,100,'2026-12-24 18:01:47.983'),(262412778084503552,1,'OA_LEAVE','OA','20261226',6,100,'2026-12-26 16:03:21.476'),(262482774772985856,1,'EXPENSE','EX','20261226',2,100,'2026-12-26 15:33:30.751');
/*!40000 ALTER TABLE `sys_serial` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'platform_base'
--

--
-- Dumping routines for database 'platform_base'
--

--
-- Current Database: `platform_file`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `platform_file` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `platform_file`;

--
-- Table structure for table `sys_file`
--

DROP TABLE IF EXISTS `sys_file`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_file` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `file_name` varchar(255) NOT NULL,
  `object_key` varchar(255) NOT NULL COMMENT 'MinIO 对象键',
  `file_size` bigint NOT NULL DEFAULT '0',
  `content_type` varchar(128) DEFAULT NULL,
  `md5` varchar(32) DEFAULT NULL,
  `sha256` char(64) DEFAULT NULL,
  `biz_type` varchar(32) DEFAULT NULL,
  `biz_id` varchar(64) DEFAULT NULL,
  `created_by` bigint unsigned DEFAULT NULL,
  `upload_status` tinyint NOT NULL DEFAULT '1',
  `deleted` tinyint NOT NULL DEFAULT '0',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_biz` (`biz_type`,`biz_id`),
  KEY `idx_tenant_sha256` (`tenant_id`,`sha256`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='文件元数据';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_file`
--

LOCK TABLES `sys_file` WRITE;
/*!40000 ALTER TABLE `sys_file` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_file` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'platform_file'
--

--
-- Dumping routines for database 'platform_file'
--

--
-- Current Database: `platform_notify`
--

CREATE DATABASE /*!32312 IF NOT EXISTS*/ `platform_notify` /*!40100 DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci */ /*!80016 DEFAULT ENCRYPTION='N' */;

USE `platform_notify`;

--
-- Table structure for table `notify_message`
--

DROP TABLE IF EXISTS `notify_message`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `notify_message` (
  `id` bigint unsigned NOT NULL COMMENT '雪花主键',
  `tenant_id` bigint unsigned NOT NULL COMMENT '租户 ID',
  `template_code` varchar(64) NOT NULL DEFAULT '' COMMENT '模板编码',
  `channel` varchar(16) NOT NULL DEFAULT 'INBOX' COMMENT '渠道：INBOX/EMAIL/SMS/WEBHOOK',
  `receiver_id` bigint unsigned NOT NULL COMMENT '接收人用户 ID',
  `title` varchar(255) NOT NULL DEFAULT '' COMMENT '渲染后的标题',
  `content` text NOT NULL COMMENT '渲染后的正文',
  `biz_type` varchar(32) NOT NULL DEFAULT '' COMMENT '业务类型',
  `biz_id` varchar(64) NOT NULL DEFAULT '' COMMENT '业务主键',
  `status` tinyint NOT NULL DEFAULT '0' COMMENT '阅读状态：0 未读 1 已读',
  `send_status` tinyint NOT NULL DEFAULT '0' COMMENT '投递状态：0 待发 1 成功 2 失败',
  `retry_count` int NOT NULL DEFAULT '0' COMMENT '重试次数',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  `read_time` datetime(3) DEFAULT NULL COMMENT '阅读时间',
  `send_time` datetime(3) DEFAULT NULL COMMENT '投递时间',
  PRIMARY KEY (`id`),
  KEY `idx_receiver_status` (`receiver_id`,`status`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`),
  KEY `idx_biz` (`biz_type`,`biz_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知消息';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `notify_message`
--

LOCK TABLES `notify_message` WRITE;
/*!40000 ALTER TABLE `notify_message` DISABLE KEYS */;
INSERT INTO `notify_message` VALUES (262485356132208640,1,'wf_process_finished','INBOX',1,'流程办理结果通知','流程 262482944902311936（业务 fin_expense/EX20261226-000002）已结束，结果为：APPROVED，结束时间：2026-12-26T15:43:04+08:00。','fin_expense','EX20261226-000002',1,1,0,'2026-12-26 15:43:05.645','2026-12-26 15:46:00.278','2026-12-26 15:43:05.645'),(262490456439427072,1,'wf_task_created','INBOX',1,'您有新的待办：部门审批','流程「请假审批流程」的节点「部门审批」已到达，业务单号 oa_leave/OA20261226-000006，到达时间：2026-12-26T16:03:21+08:00，请及时处理。（PERSONAL 2026-12-28 请假）','oa_leave','OA20261226-000006',1,1,0,'2026-12-26 16:03:21.653','2026-12-31 15:38:11.467','2026-12-26 16:03:21.653'),(264286936917643264,1,'wf_process_finished','INBOX',1,'流程办理结果通知','流程 262490455848005632（业务 oa_leave/OA20261226-000006）已结束，结果为：APPROVED，结束时间：2026-12-31T15:01:55+08:00。','oa_leave','OA20261226-000006',1,1,0,'2026-12-31 15:01:55.975','2026-12-31 15:38:12.499','2026-12-31 15:01:55.975');
/*!40000 ALTER TABLE `notify_message` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `notify_send_log`
--

DROP TABLE IF EXISTS `notify_send_log`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `notify_send_log` (
  `id` bigint unsigned NOT NULL COMMENT '雪花主键',
  `tenant_id` bigint unsigned NOT NULL COMMENT '租户 ID',
  `message_id` bigint unsigned NOT NULL COMMENT '消息 ID',
  `channel` varchar(16) NOT NULL COMMENT '投递渠道',
  `target` varchar(255) NOT NULL DEFAULT '' COMMENT '投递目标（邮箱/手机号/回调地址）',
  `result` tinyint NOT NULL DEFAULT '0' COMMENT '投递结果：0 未投递 1 成功 2 失败',
  `error_msg` varchar(512) NOT NULL DEFAULT '' COMMENT '失败原因',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  PRIMARY KEY (`id`),
  KEY `idx_message` (`message_id`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知投递日志';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `notify_send_log`
--

LOCK TABLES `notify_send_log` WRITE;
/*!40000 ALTER TABLE `notify_send_log` DISABLE KEYS */;
INSERT INTO `notify_send_log` VALUES (262485356148985856,1,262485356132208640,'INBOX','user:1',1,'','2026-12-26 15:43:05.645'),(262490456447815680,1,262490456439427072,'INBOX','user:1',1,'','2026-12-26 16:03:21.653'),(264286936926031872,1,264286936917643264,'INBOX','user:1',1,'','2026-12-31 15:01:55.975');
/*!40000 ALTER TABLE `notify_send_log` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `notify_template`
--

DROP TABLE IF EXISTS `notify_template`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `notify_template` (
  `id` bigint unsigned NOT NULL COMMENT '雪花主键',
  `tenant_id` bigint unsigned NOT NULL COMMENT '租户 ID',
  `template_code` varchar(64) NOT NULL COMMENT '模板编码',
  `template_name` varchar(128) NOT NULL COMMENT '模板名称',
  `channel` varchar(16) NOT NULL COMMENT '渠道：INBOX/EMAIL/SMS/WEBHOOK',
  `title_tpl` varchar(255) NOT NULL DEFAULT '' COMMENT '标题模板，占位符 {{.var}}',
  `content_tpl` text NOT NULL COMMENT '正文模板，占位符 {{.var}}',
  `enabled` tinyint NOT NULL DEFAULT '1' COMMENT '是否启用：1 启用 0 停用',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_tpl_channel` (`tenant_id`,`template_code`,`channel`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知模板';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `notify_template`
--

LOCK TABLES `notify_template` WRITE;
/*!40000 ALTER TABLE `notify_template` DISABLE KEYS */;
INSERT INTO `notify_template` VALUES (261501997918720000,1,'task_assigned','任务分配通知','INBOX','您有新的待办：{{.taskName}}','尊敬的用户，流程【{{.taskName}}】已分配给您，请于 {{.dueDate}} 前处理。',1,'2026-12-23 22:35:34.777','2026-12-23 22:35:34.777'),(261792791288352768,1,'CHAIN_NOTICE','联调通知','INBOX','联调通知 {{.title}}','本次联调：{{.msg}}',1,'2026-12-24 17:51:05.319','2026-12-24 17:51:05.319'),(261794052704309248,1,'CHAIN_NOTICE2','联调通知2','INBOX','联调 {{.title}}','内容 {{.msg}}',1,'2026-12-24 17:56:06.064','2026-12-24 17:56:06.064');
/*!40000 ALTER TABLE `notify_template` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_idempotent`
--

DROP TABLE IF EXISTS `sys_idempotent`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_idempotent` (
  `id` bigint unsigned NOT NULL,
  `idem_key` varchar(128) NOT NULL,
  `biz_type` varchar(32) NOT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='消费幂等表';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_idempotent`
--

LOCK TABLES `sys_idempotent` WRITE;
/*!40000 ALTER TABLE `sys_idempotent` DISABLE KEYS */;
INSERT INTO `sys_idempotent` VALUES (262485356157374464,'platform.wf.process.finished.v1:wf-finished-262482944902311936','notify_consume','2026-12-26 15:43:05.650'),(262490456452009984,'platform.wf.task.created.v1:wf-task-created-262490455856394243-1','notify_consume','2026-12-26 16:03:21.655'),(264286936938614784,'platform.workflow.process.completed.v1:wf-finished-262490455848005632','notify_consume','2026-12-31 15:01:55.980');
/*!40000 ALTER TABLE `sys_idempotent` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Table structure for table `sys_outbox`
--

DROP TABLE IF EXISTS `sys_outbox`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_outbox` (
  `id` bigint unsigned NOT NULL,
  `tenant_id` bigint unsigned NOT NULL,
  `event_id` varchar(64) NOT NULL,
  `topic` varchar(128) NOT NULL,
  `event_type` varchar(64) NOT NULL,
  `payload` json NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count` int NOT NULL DEFAULT '0',
  `next_retry_time` datetime(3) DEFAULT NULL,
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`,`next_retry_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='事务消息发件箱';
/*!40101 SET character_set_client = @saved_cs_client */;

--
-- Dumping data for table `sys_outbox`
--

LOCK TABLES `sys_outbox` WRITE;
/*!40000 ALTER TABLE `sys_outbox` DISABLE KEYS */;
/*!40000 ALTER TABLE `sys_outbox` ENABLE KEYS */;
UNLOCK TABLES;

--
-- Dumping events for database 'platform_notify'
--

--
-- Dumping routines for database 'platform_notify'
--
/*!40103 SET TIME_ZONE=@OLD_TIME_ZONE */;

/*!40101 SET SQL_MODE=@OLD_SQL_MODE */;
/*!40014 SET FOREIGN_KEY_CHECKS=@OLD_FOREIGN_KEY_CHECKS */;
/*!40014 SET UNIQUE_CHECKS=@OLD_UNIQUE_CHECKS */;
/*!40101 SET CHARACTER_SET_CLIENT=@OLD_CHARACTER_SET_CLIENT */;
/*!40101 SET CHARACTER_SET_RESULTS=@OLD_CHARACTER_SET_RESULTS */;
/*!40101 SET COLLATION_CONNECTION=@OLD_COLLATION_CONNECTION */;
/*!40111 SET SQL_NOTES=@OLD_SQL_NOTES */;

-- Dump completed on 2026-12-31 16:48:38
