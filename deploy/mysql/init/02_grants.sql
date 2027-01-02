-- 02_grants.sql
-- 业务账号 `strata` 的库级授权脚本（幂等）。 | Repository-level authorization script (idempotent) for business account 'strata'.
-- 背景：官方 mysql 镜像的 MYSQL_USER 仅被授予 MYSQL_DATABASE 指定的单个库， | Background: The official MySQL mirror MYSQL_USER is only granted to a single library specified by MYSQL_DATABASE,
-- 其余业务库需在此显式授权，否则服务运行期读写会报 ERROR 1142。 | Other business databases need explicit authorization here, otherwise read/write during service runtime will report ERROR 1142.
-- 说明：MySQL 权限表中的库名支持通配符，`_` 会被当作单字符通配， | Note: Database names in MySQL privilege tables support wildcards, `_` is treated as a single character for match
-- 因此库名中的下划线必须转义为 `\_`，否则授权范围会被意外放大。 | Therefore, the underscore in the library name must be escaped to '\_'; otherwise, the scope of authorization will be unexpectedly expanded.

GRANT ALL PRIVILEGES ON `strata\_iam`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `strata\_base`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `strata\_file`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `strata\_notify`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `strata\_ai`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `strata\_wf`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `biz\_oa`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `biz\_finance`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `biz\_operation`.* TO 'strata'@'%';
GRANT ALL PRIVILEGES ON `biz\_bi`.* TO 'strata'@'%';

FLUSH PRIVILEGES;
