// libraryPrefixes.ts — kitaplık / çerçeve sınıf önekleri: internal/stackparse
// listesinin birebir kopyası (TestLibraryPrefixesMatchFrontend pinler). Kopya,
// çünkü karar istek atmadan verilmeli: paylaşım sayfasında istek yok.
const PREFIXES = [
  'java.', 'javax.', 'jakarta.', 'sun.', 'jdk.', 'org.springframework.', 'org.apache.', 'org.jboss.', 'io.undertow.',
  'com.sun.', 'org.wildfly.', 'org.xnio.', 'org.picketbox.', 'org.infinispan.', 'org.jgroups.', 'com.arjuna.',
  'org.glassfish.', 'org.eclipse.', 'org.omg.', 'com.ibm.', 'weblogic.', 'org.hibernate.', 'feign.', 'io.netty.',
  'okhttp3.', 'okio.', 'com.fasterxml.', 'io.github.resilience4j.', 'com.netflix.', 'org.aspectj.', 'net.bytebuddy.',
  'org.mybatis.', 'org.quartz.', 'io.quarkus.', 'io.vertx.', 'io.smallrye.', 'io.grpc.', 'com.google.',
  'io.micrometer.', 'io.opentelemetry.', 'io.reactivex.', 'reactor.', 'org.reactivestreams.', 'org.slf4j.',
  'ch.qos.logback.', 'com.zaxxer.', 'com.mchange.', 'org.keycloak.', 'redis.clients.', 'io.lettuce.', 'com.mongodb.',
  'org.elasticsearch.', 'co.elastic.', 'com.hazelcast.', 'org.redisson.', 'com.rabbitmq.', 'io.confluent.',
  'com.datastax.', 'com.couchbase.', 'com.github.benmanes.', 'org.thymeleaf.', 'freemarker.', 'com.querydsl.',
  'org.jooq.', 'org.flywaydb.', 'liquibase.', 'org.modelmapper.', 'org.mapstruct.', 'retrofit2.', 'com.squareup.',
  'org.camunda.', 'org.flowable.', 'org.activiti.', 'org.drools.', 'org.kie.', 'net.sf.', 'javassist.', 'org.antlr.',
  'org.dom4j.', 'org.xml.', 'org.w3c.', 'org.json.', 'org.yaml.', 'org.jsoup.', 'org.joda.', 'org.bouncycastle.',
  'io.jsonwebtoken.', 'com.nimbusds.', 'com.amazonaws.', 'software.amazon.', 'com.azure.', 'io.swagger.',
  'org.springdoc.', 'org.junit.', 'org.mockito.', 'org.opensearch.', 'io.prometheus.', 'net.logstash.', 'kotlin.',
  'kotlinx.', 'scala.', 'akka.', 'groovy.', 'org.codehaus.groovy.', 'com.sap.', 'com.sybase.', 'com.informix.',
  'net.sourceforge.jtds.', 'org.hsqldb.', 'org.sqlite.', 'oracle.jdbc.', 'oracle.ucp.', 'oracle.net.', 'com.mysql.',
  'org.postgresql.', 'com.microsoft.sqlserver.', 'org.h2.', 'org.mariadb.', 'System.', 'Microsoft.', 'Npgsql.',
  'Oracle.ManagedDataAccess.', 'Newtonsoft.', 'Castle.', 'Polly.', 'StackExchange.', 'Serilog.', 'NLog.', 'Grpc.',
  'Dapper.', 'Swashbuckle.', 'Hangfire.', 'MassTransit.', 'MediatR.', 'AutoMapper.', 'RestSharp.',
  'FluentValidation.', 'Quartz.', 'Confluent.', 'RabbitMQ.', 'MongoDB.', 'MySql.', 'MySqlConnector.',
  'Elasticsearch.Net.', 'Elastic.', 'Nest.', 'Autofac.', 'Ninject.', 'SimpleInjector.', 'NHibernate.', 'log4net.',
  'Refit.', 'Flurl.', 'Ocelot.', 'Yarp.', 'OpenTelemetry.', 'IdentityModel.', 'IdentityServer4.', 'Azure.', 'Amazon.',
  'Google.', 'NServiceBus.', 'Rebus.', 'HotChocolate.', 'GraphQL.', 'NSwag.', 'Topshelf.', 'CsvHelper.',
  'OfficeOpenXml.', 'ServiceStack.', 'IBM.', 'Devart.',
];

export const isLibraryClass = (cls: string): boolean => PREFIXES.some(p => cls.startsWith(p));
