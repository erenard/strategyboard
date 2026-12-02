-- schema.sql is the schema of the production dump, without its rows: the ported suites rebuild the
-- tables of a scratch database in milliseconds and load their own fixtures, so a fresh clone runs
-- them with no dump and no Play. Names, bit(1) columns, camelCase fields and the FK names Play's
-- Hibernate generated are kept verbatim - the GORM tags in src/models address them.
--
-- The forum tables (Attachment, Category, Forum, Message, Permission, Post, Topic) stay even though no
-- Go struct maps them any more: production keeps them with their rows, and the two behaviours the CRUD
-- suites pin depend on them - src/crud/store.go's DELETE FROM Permission for a UserGroup, and the
-- legacy foreign keys that refuse deleting a User. The fixtures load no rows into them; a suite that
-- needs a legacy row inserts it with raw SQL.
--
-- Extracted from mysql_dump-www-2026-11-22-17h57.sql. The AUTO_INCREMENT=<n> table options are
-- dropped: Fixtures.deleteDatabase() recreates the tables, so the next insert is always id 1 and
-- the ids the assertions pin (Admin=1, Bob=3, the scenarios 1..5) hold.

SET FOREIGN_KEY_CHECKS = 0;

DROP TABLE IF EXISTS `Attachment`;
DROP TABLE IF EXISTS `Category`;
DROP TABLE IF EXISTS `Forum`;
DROP TABLE IF EXISTS `Game`;
DROP TABLE IF EXISTS `Message`;
DROP TABLE IF EXISTS `Permission`;
DROP TABLE IF EXISTS `PlayedGame`;
DROP TABLE IF EXISTS `PlayedGameScore`;
DROP TABLE IF EXISTS `Post`;
DROP TABLE IF EXISTS `Scenario`;
DROP TABLE IF EXISTS `Topic`;
DROP TABLE IF EXISTS `User`;
DROP TABLE IF EXISTS `UserGroup`;

CREATE TABLE `Attachment` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `at` datetime DEFAULT NULL,
  `description` varchar(255) DEFAULT NULL,
  `downloads` int(11) DEFAULT NULL,
  `filename` varchar(255) DEFAULT NULL,
  `mimetype` varchar(255) DEFAULT NULL,
  `realfilename` varchar(255) DEFAULT NULL,
  `size` int(11) DEFAULT NULL,
  `message_id` bigint(20) DEFAULT NULL,
  `post_id` bigint(20) DEFAULT NULL,
  `user_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK1C93543F44EF4AB` (`user_id`),
  KEY `FK1C93543DA5847E9` (`message_id`),
  KEY `FK1C93543E5C0488B` (`post_id`),
  CONSTRAINT `FK1C93543DA5847E9` FOREIGN KEY (`message_id`) REFERENCES `Message` (`id`),
  CONSTRAINT `FK1C93543E5C0488B` FOREIGN KEY (`post_id`) REFERENCES `Post` (`id`),
  CONSTRAINT `FK1C93543F44EF4AB` FOREIGN KEY (`user_id`) REFERENCES `User` (`id`),
  CONSTRAINT `FK8k63le47l4r5atsco7nsvqsr4` FOREIGN KEY (`message_id`) REFERENCES `Message` (`id`),
  CONSTRAINT `FKdag25surrkd804ey5w8c7swas` FOREIGN KEY (`post_id`) REFERENCES `Post` (`id`),
  CONSTRAINT `FKgxih7b2229bket8w2m5y9q6qx` FOREIGN KEY (`user_id`) REFERENCES `User` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Category` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `displayOrder` int(11) DEFAULT NULL,
  `name` varchar(255) DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Forum` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `description` varchar(255) DEFAULT NULL,
  `displayOrder` int(11) DEFAULT NULL,
  `locked` bit(1) DEFAULT NULL,
  `name` varchar(255) DEFAULT NULL,
  `category_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK40E9D011EECB34B` (`category_id`),
  CONSTRAINT `FK40E9D011EECB34B` FOREIGN KEY (`category_id`) REFERENCES `Category` (`id`),
  CONSTRAINT `FKfqka4xcr260hrxlxe8lf7f7kl` FOREIGN KEY (`category_id`) REFERENCES `Category` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Game` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `name` varchar(255) DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Message` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `at` datetime DEFAULT NULL,
  `content` longtext DEFAULT NULL,
  `readed` bit(1) DEFAULT NULL,
  `subject` varchar(255) DEFAULT NULL,
  `from_id` bigint(20) DEFAULT NULL,
  `to_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK9C2397E73AA93FB` (`to_id`),
  KEY `FK9C2397E7D9A7486C` (`from_id`),
  CONSTRAINT `FK9C2397E73AA93FB` FOREIGN KEY (`to_id`) REFERENCES `User` (`id`),
  CONSTRAINT `FK9C2397E7D9A7486C` FOREIGN KEY (`from_id`) REFERENCES `User` (`id`),
  CONSTRAINT `FKgp91llb91jj80238hqqoetgnn` FOREIGN KEY (`to_id`) REFERENCES `User` (`id`),
  CONSTRAINT `FKh2wu6uugsvljlsrxa6veqiol4` FOREIGN KEY (`from_id`) REFERENCES `User` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Permission` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `accessLevel` int(11) DEFAULT NULL,
  `category_id` bigint(20) DEFAULT NULL,
  `group_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK57F7A1EF1EECB34B` (`category_id`),
  KEY `FK57F7A1EF7900381E` (`group_id`),
  CONSTRAINT `FK57F7A1EF1EECB34B` FOREIGN KEY (`category_id`) REFERENCES `Category` (`id`),
  CONSTRAINT `FK57F7A1EF7900381E` FOREIGN KEY (`group_id`) REFERENCES `UserGroup` (`id`),
  CONSTRAINT `FKgtikni5kqjsmn964806b4bws0` FOREIGN KEY (`group_id`) REFERENCES `UserGroup` (`id`),
  CONSTRAINT `FKqg095m82yq4tfd190suwqvlb7` FOREIGN KEY (`category_id`) REFERENCES `Category` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `PlayedGame` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `begin` datetime DEFAULT NULL,
  `end` datetime DEFAULT NULL,
  `scenario_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FKF2F2958570374C2F` (`scenario_id`),
  CONSTRAINT `FK98yjj7u8sx8x0ihxegr8fsabm` FOREIGN KEY (`scenario_id`) REFERENCES `Scenario` (`id`),
  CONSTRAINT `FKF2F2958570374C2F` FOREIGN KEY (`scenario_id`) REFERENCES `Scenario` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `PlayedGameScore` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `achivement` double NOT NULL,
  `presenceRatio` double NOT NULL,
  `playedGame_id` bigint(20) DEFAULT NULL,
  `user_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK3E17640DF44EF4AB` (`user_id`),
  KEY `FK3E17640DC9E1EEF` (`playedGame_id`),
  CONSTRAINT `FK2qjfumkdgcweihpt7cnkq5prj` FOREIGN KEY (`playedGame_id`) REFERENCES `PlayedGame` (`id`),
  CONSTRAINT `FK3E17640DC9E1EEF` FOREIGN KEY (`playedGame_id`) REFERENCES `PlayedGame` (`id`),
  CONSTRAINT `FK3E17640DF44EF4AB` FOREIGN KEY (`user_id`) REFERENCES `User` (`id`),
  CONSTRAINT `FK3yssvy2x4k0h3hfwhyvt0capm` FOREIGN KEY (`user_id`) REFERENCES `User` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Post` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `content` longtext DEFAULT NULL,
  `editedAt` datetime DEFAULT NULL,
  `postedAt` datetime DEFAULT NULL,
  `subject` varchar(255) DEFAULT NULL,
  `postedBy_id` bigint(20) DEFAULT NULL,
  `topic_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK260CC048D7EAC0` (`postedBy_id`),
  KEY `FK260CC06C4DEEA9` (`topic_id`),
  CONSTRAINT `FK260CC048D7EAC0` FOREIGN KEY (`postedBy_id`) REFERENCES `User` (`id`),
  CONSTRAINT `FK260CC06C4DEEA9` FOREIGN KEY (`topic_id`) REFERENCES `Topic` (`id`),
  CONSTRAINT `FK8ec3j9aemfmjc1jtyyxlo0u95` FOREIGN KEY (`topic_id`) REFERENCES `Topic` (`id`),
  CONSTRAINT `FKkngcdi1lin77up0i7d11st67q` FOREIGN KEY (`postedBy_id`) REFERENCES `User` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Scenario` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `name` varchar(255) DEFAULT NULL,
  `game_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FKD59FD7B0D82B5B6F` (`game_id`),
  CONSTRAINT `FKD59FD7B0D82B5B6F` FOREIGN KEY (`game_id`) REFERENCES `Game` (`id`),
  CONSTRAINT `FKrjpr8xkxbgpokg8c71exsfxp8` FOREIGN KEY (`game_id`) REFERENCES `Game` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `Topic` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `hidden` bit(1) DEFAULT NULL,
  `locked` bit(1) DEFAULT NULL,
  `views` int(11) DEFAULT NULL,
  `forum_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK4D3DD0FC14F9169` (`forum_id`),
  CONSTRAINT `FK4D3DD0FC14F9169` FOREIGN KEY (`forum_id`) REFERENCES `Forum` (`id`),
  CONSTRAINT `FKi24mw76xkyhixj5owac0gc7jx` FOREIGN KEY (`forum_id`) REFERENCES `Forum` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `User` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `active` bit(1) DEFAULT NULL,
  `confirmed` bit(1) DEFAULT NULL,
  `email` varchar(255) DEFAULT NULL,
  `name` varchar(255) DEFAULT NULL,
  `passwordHash` varchar(255) DEFAULT NULL,
  `uuid` varchar(255) DEFAULT NULL,
  `group_id` bigint(20) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `FK285FEB7900381E` (`group_id`),
  CONSTRAINT `FK285FEB7900381E` FOREIGN KEY (`group_id`) REFERENCES `UserGroup` (`id`),
  CONSTRAINT `FK35tx5frmu98u2fpio9p4p8dig` FOREIGN KEY (`group_id`) REFERENCES `UserGroup` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;
CREATE TABLE `UserGroup` (
  `id` bigint(20) NOT NULL AUTO_INCREMENT,
  `admin` bit(1) DEFAULT NULL,
  `description` varchar(255) DEFAULT NULL,
  `name` varchar(255) DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3 COLLATE=utf8mb3_general_ci;

SET FOREIGN_KEY_CHECKS = 1;
